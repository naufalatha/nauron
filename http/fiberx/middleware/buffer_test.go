package middleware_test

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// Fiber reuses request buffers; span attributes are exported later, so they must be copies.
func TestSpanAttrsSurviveBufferReuse(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	srv := newServer(io.Discard)
	srv.Handle(fiber.MethodGet, "/items/:id", func(c *fiber.Ctx) error { return c.SendString("ok") })
	srv.Handle(fiber.MethodPost, "/other/:id", func(c *fiber.Ctx) error { return c.SendString("ok") })
	paths := []string{"/items/aaaaaaaaaaaaaaaa", "/other/bbbbbbbbbbbbbbbb", "/items/cccccccccccccccc"}
	for i, p := range paths {
		method := "GET"
		if i == 1 {
			method = "POST"
		}
		if _, err := srv.App().Test(httptest.NewRequest(method, p, nil)); err != nil {
			t.Fatal(err)
		}
	}
	for i, s := range rec.Ended() {
		for _, a := range s.Attributes() {
			if a.Key == "url.path" && a.Value.AsString() != paths[i] {
				t.Errorf("span %d url.path = %q, want %q", i, a.Value.AsString(), paths[i])
			}
			if a.Key == "http.request.method" && (a.Value.AsString() == "POST") != (i == 1) {
				t.Errorf("span %d method = %q", i, a.Value.AsString())
			}
		}
	}
}
