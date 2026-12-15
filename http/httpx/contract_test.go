package httpx_test

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/http/httpx"
	"github.com/naufalatha/nauron/internal/httpcore/httpcoretest"
)

func chiRoute(r *http.Request) string { return chi.RouteContext(r.Context()).RoutePattern() }

func TestContract(t *testing.T) {
	httpcoretest.Contract(t, func(log *slog.Logger) httpcoretest.App {
		r := chi.NewRouter()
		r.Use(httpx.Middleware(log, httpx.WithRoute(chiRoute)))
		r.NotFound(httpx.NotFound)
		r.MethodNotAllowed(httpx.MethodNotAllowed)
		r.Get("/items/{id}", func(w http.ResponseWriter, r *http.Request) {
			httpx.OK(w, r, map[string]string{"id": chi.URLParam(r, "id")})
		})
		r.Get("/list", func(w http.ResponseWriter, r *http.Request) {
			httpx.List(w, r, []int{1, 2}, response.Meta{Page: 1, PerPage: 10, Total: 2})
		})
		r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
		r.Get("/fail", func(w http.ResponseWriter, r *http.Request) { httpx.Fail(w, r, errors.New("db down")) })
		r.With(httpx.AuthUser()).Get("/me", func(w http.ResponseWriter, r *http.Request) { httpx.OK(w, r, "me") })
		r.Post("/items", func(w http.ResponseWriter, r *http.Request) {
			var it httpcoretest.Item
			if err := httpx.Bind(r, &it); err != nil {
				httpx.Fail(w, r, err)
				return
			}
			httpx.Created(w, r, it)
		})
		return httpcoretest.App{
			ItemRoute: "/items/{id}",
			Do: func(req *http.Request) *http.Response {
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				return w.Result()
			},
		}
	})
}
