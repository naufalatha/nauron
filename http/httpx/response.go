package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// OK writes 200 with data.
func OK(w http.ResponseWriter, r *http.Request, data any) { write(w, r, http.StatusOK, data, nil) }

// Created writes 201 with data.
func Created(w http.ResponseWriter, r *http.Request, data any) {
	write(w, r, http.StatusCreated, data, nil)
}

// List writes 200 with data and pagination meta.
func List(w http.ResponseWriter, r *http.Request, data any, meta response.Meta) {
	write(w, r, http.StatusOK, data, &meta)
}

func write(w http.ResponseWriter, r *http.Request, status int, data any, meta *response.Meta) {
	writeJSON(w, status, httpcore.OKBody(data, meta, requestctx.From(r.Context()).RequestID))
}

// Fail writes the error envelope: *response.Error keeps its status/code, anything else is a
// 500 with a generic message so internals never leak. A 5xx is logged (slog.Default) and
// recorded on the request span. Nothing is written if the response has already started.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	e := httpcore.Failure(r.Context(), slog.Default(), err, r.URL.Path)
	if sw, ok := w.(*statusWriter); ok && sw.written() {
		return
	}
	writeJSON(w, e.Status, httpcore.ErrorBody(e, requestctx.From(r.Context()).RequestID))
}

// NotFound answers an unknown route with the 404 envelope (chi: r.NotFound(httpx.NotFound)).
func NotFound(w http.ResponseWriter, r *http.Request) {
	Fail(w, r, httpcore.NotFound(r.Method, r.URL.Path))
}

// MethodNotAllowed answers a known path with another method (chi: r.MethodNotAllowed(...)).
//
// shortcut: http.ServeMux has no hook for 405, so there it stays plain text; use chi if it matters.
func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	Fail(w, r, httpcore.MethodNotAllowed())
}

func writeJSON(w http.ResponseWriter, status int, body response.Body) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
