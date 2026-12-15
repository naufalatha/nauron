package fiberx_test

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/http/fiberx"
	"github.com/naufalatha/nauron/http/fiberx/middleware"
	"github.com/naufalatha/nauron/internal/httpcore/httpcoretest"
)

func TestContract(t *testing.T) {
	httpcoretest.Contract(t, func(log *slog.Logger) httpcoretest.App {
		srv := fiberx.New(fiberx.WithLogger(log))
		srv.Handle(fiber.MethodGet, "/items/:id", func(c fiber.Ctx) error { return fiberx.OK(c, fiber.Map{"id": c.Params("id")}) })
		srv.Handle(fiber.MethodGet, "/list", func(c fiber.Ctx) error {
			return fiberx.List(c, []int{1, 2}, response.Meta{Page: 1, PerPage: 10, Total: 2})
		})
		srv.Handle(fiber.MethodGet, "/boom", func(c fiber.Ctx) error { panic("boom") })
		srv.Handle(fiber.MethodGet, "/fail", func(c fiber.Ctx) error { return errors.New("db down") })
		srv.Handle(fiber.MethodGet, "/me", func(c fiber.Ctx) error { return fiberx.OK(c, "me") }, middleware.AuthUser())
		srv.Handle(fiber.MethodPost, "/items", func(c fiber.Ctx) error {
			var it httpcoretest.Item
			if err := fiberx.Bind(c, &it); err != nil {
				return err
			}
			return fiberx.Created(c, it)
		})
		// a real listener, not app.Test: Fiber enforces the body limit in the server
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = srv.App().Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
		t.Cleanup(func() { _ = srv.App().Shutdown() })
		return httpcoretest.App{
			ItemRoute: "/items/:id",
			Do: func(r *http.Request) *http.Response {
				r.RequestURI, r.URL.Scheme, r.URL.Host = "", "http", ln.Addr().String()
				res, err := http.DefaultClient.Do(r)
				if err != nil {
					t.Fatal(err)
				}
				return res
			},
		}
	})
}
