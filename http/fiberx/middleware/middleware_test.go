package middleware_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/http/fiberx"
	"github.com/naufalatha/nauron/http/fiberx/middleware"
)

func newServer(logs io.Writer) *fiberx.Server {
	return fiberx.New(fiberx.WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
}

func TestTracingAndContext(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	srv := newServer(io.Discard)
	var got requestctx.Values
	srv.Handle(fiber.MethodGet, "/users/:id", func(c *fiber.Ctx) error {
		got = requestctx.From(c.UserContext())
		return c.SendString("ok")
	})
	srv.Handle(fiber.MethodGet, "/boom", func(c *fiber.Ctx) error { return errors.New("db down") })
	app := srv.App()

	req := httptest.NewRequest("GET", "/users/42", nil)
	req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	req.Header.Set("X-Request-ID", "req-1")
	req.Header.Set("X-User-ID", "u-9")
	req.Header.Set("Accept-Language", "id-ID,id;q=0.9")
	if _, err := app.Test(req); err != nil {
		t.Fatal(err)
	}
	if want := (requestctx.Values{RequestID: "req-1", UserID: "u-9", Language: "id-ID"}); got != want {
		t.Fatalf("context = %+v, want %+v", got, want)
	}

	resp, err := app.Test(httptest.NewRequest("GET", "/boom", nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 500 || bytes.Contains(body, []byte("db down")) {
		t.Fatalf("boom: %d %s", resp.StatusCode, body)
	}
	if _, err := app.Test(httptest.NewRequest("GET", "/health", nil)); err != nil {
		t.Fatal(err)
	}

	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("want 2 spans (none for /health), got %d", len(spans))
	}
	ok, boom := spans[0], spans[1]
	if ok.Name() != "GET /users/:id" {
		t.Errorf("span name = %q", ok.Name())
	}
	if ok.SpanContext().TraceID().String() != "0af7651916cd43dd8448eb211c80319c" || ok.Parent().SpanID().String() != "b7ad6b7169203331" {
		t.Errorf("incoming traceparent not continued: trace=%s parent=%s", ok.SpanContext().TraceID(), ok.Parent().SpanID())
	}
	if ok.SpanKind() != trace.SpanKindServer || ok.Status().Code == codes.Error {
		t.Errorf("ok span kind=%v status=%v", ok.SpanKind(), ok.Status())
	}
	if boom.Status().Code != codes.Error || len(boom.Events()) == 0 {
		t.Errorf("500 span: status=%v events=%d", boom.Status(), len(boom.Events()))
	}
}

func TestRequestID(t *testing.T) {
	srv := newServer(io.Discard)
	srv.Handle(fiber.MethodGet, "/", func(c *fiber.Ctx) error { return c.SendString(requestctx.From(c.UserContext()).RequestID) })

	for in, keep := range map[string]bool{"": false, "abc": true, strings.Repeat("x", 129): false} {
		req := httptest.NewRequest("GET", "/", nil)
		if in != "" {
			req.Header.Set("X-Request-ID", in)
		}
		resp, err := srv.App().Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		id := resp.Header.Get("X-Request-ID")
		if id == "" || string(body) != id || (id == in) != keep {
			t.Errorf("in=%.10q: header=%q body=%q keep=%v", in, id, body, keep)
		}
	}
}

func TestAccessLogAndNotFound(t *testing.T) {
	var logs bytes.Buffer
	srv := newServer(&logs)
	resp, err := srv.App().Test(httptest.NewRequest("GET", "/nope", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 404 || resp.Header.Get("X-Request-ID") == "" {
		t.Fatalf("404: status=%d request id=%q", resp.StatusCode, resp.Header.Get("X-Request-ID"))
	}
	if !strings.Contains(logs.String(), `"status":404`) || !strings.Contains(logs.String(), `"duration_ms":`) {
		t.Fatalf("404 not access-logged: %s", logs.String())
	}
}

func TestAuthUser(t *testing.T) {
	srv := newServer(io.Discard)
	srv.Handle(fiber.MethodGet, "/me", func(c *fiber.Ctx) error { return c.SendString("me") }, middleware.AuthUser())

	resp, _ := srv.App().Test(httptest.NewRequest("GET", "/me", nil))
	if resp.StatusCode != 401 {
		t.Fatalf("no user: status %d", resp.StatusCode)
	}
	req := httptest.NewRequest("GET", "/me", nil)
	req.Header.Set("X-User-ID", "u1")
	resp, _ = srv.App().Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("with user: status %d", resp.StatusCode)
	}
}
