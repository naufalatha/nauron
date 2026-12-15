// Package httpcoretest is the behaviour every nauron HTTP adapter must share. Each adapter's
// tests call Contract with an app built the adapter's way.
package httpcoretest

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
)

// App is an adapter's app under test.
type App struct {
	Do        func(*http.Request) *http.Response
	ItemRoute string // route pattern of the GET item route, e.g. "/items/:id" or "/items/{id}"
}

// Item is the body POST /items binds into.
type Item struct {
	Name string `json:"name" validate:"required"`
}

// Contract checks the shared behaviour. build gets the logger to pass to the adapter (it is
// also slog's default during the test) and must register, behind the adapter's full chain
// plus its health/404/405 setup:
//
//	GET  item route      → OK {"id": <id>}
//	GET  /list           → List([]int{1,2}, Meta{Page:1, PerPage:10, Total:2})
//	GET  /boom           → panic("boom")
//	GET  /fail           → fail with errors.New("db down") the adapter's usual way
//	GET  /me (AuthUser)  → OK "me"
//	POST /items          → Bind into Item, then Created
func Contract(t *testing.T, build func(log *slog.Logger) App) {
	logs := &capture{}
	log := slog.New(logs)
	prev := slog.Default()
	slog.SetDefault(log)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		slog.SetDefault(prev)
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	app := build(log)

	run := func(name string, f func(t *testing.T, spans *tracetest.SpanRecorder)) {
		t.Run(name, func(t *testing.T) {
			rec := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
			logs.reset()
			f(t, rec)
		})
	}
	do := func(t *testing.T, method, path, body string, header ...string) (*http.Response, response.Body, string) {
		t.Helper()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, r)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		res := app.Do(req)
		raw, _ := io.ReadAll(res.Body)
		var b response.Body
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Fatalf("%s %s: body is not the envelope: %v: %s", method, path, err, raw)
		}
		return res, b, string(raw)
	}
	expect := func(t *testing.T, res *http.Response, b response.Body, status int, code, msg string) {
		t.Helper()
		if res.StatusCode != status || b.Code != code || (msg != "" && b.Message != msg) {
			t.Fatalf("got %d %s %q, want %d %s %q", res.StatusCode, b.Code, b.Message, status, code, msg)
		}
	}

	run("request_id", func(t *testing.T, _ *tracetest.SpanRecorder) {
		res, b, _ := do(t, "GET", "/items/1", "", "X-Request-ID", "abc")
		if res.Header.Get("X-Request-ID") != "abc" || b.RequestID != "abc" {
			t.Fatalf("header=%q body=%q", res.Header.Get("X-Request-ID"), b.RequestID)
		}
		max := strings.Repeat("a", 128)
		if res, _, _ := do(t, "GET", "/items/1", "", "X-Request-ID", max); res.Header.Get("X-Request-ID") != max {
			t.Fatal("128-char id not kept")
		}
		res, b, _ = do(t, "GET", "/items/1", "", "X-Request-ID", max+"a")
		if id := res.Header.Get("X-Request-ID"); len(id) != 36 || b.RequestID != id {
			t.Fatalf("129-char id: header=%q body=%q", id, b.RequestID)
		}
	})

	run("span", func(t *testing.T, rec *tracetest.SpanRecorder) {
		do(t, "GET", "/items/42", "", "traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		spans := rec.Ended()
		if len(spans) != 1 {
			t.Fatalf("want 1 span, got %d", len(spans))
		}
		s := spans[0]
		if s.Name() != "GET "+app.ItemRoute || s.SpanKind() != trace.SpanKindServer {
			t.Errorf("name=%q kind=%v", s.Name(), s.SpanKind())
		}
		if s.SpanContext().TraceID().String() != "0af7651916cd43dd8448eb211c80319c" || s.Parent().SpanID().String() != "b7ad6b7169203331" {
			t.Errorf("traceparent not continued: %s %s", s.SpanContext().TraceID(), s.Parent().SpanID())
		}
		want := map[string]string{"http.route": app.ItemRoute, "http.request.method": "GET", "url.path": "/items/42", "http.response.status_code": "200"}
		got := map[string]string{}
		for _, a := range s.Attributes() {
			got[string(a.Key)] = a.Value.Emit()
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("attr %s = %q, want %q", k, got[k], v)
			}
		}
	})

	run("health", func(t *testing.T, rec *tracetest.SpanRecorder) {
		res, b, _ := do(t, "GET", "/health", "")
		if data, _ := b.Data.(map[string]any); res.StatusCode != 200 || data["status"] != "ok" {
			t.Fatalf("got %d %+v", res.StatusCode, b)
		}
		if n := len(rec.Ended()); n != 0 {
			t.Errorf("health traced: %d spans", n)
		}
		if logs.find("http") != nil {
			t.Error("health access-logged")
		}
	})

	run("access_log", func(t *testing.T, _ *tracetest.SpanRecorder) {
		do(t, "GET", "/items/7", "")
		e := logs.find("http")
		if e == nil {
			t.Fatal("no access log")
		}
		var keys []string
		e.rec.Attrs(func(a slog.Attr) bool { keys = append(keys, a.Key); return true })
		slices.Sort(keys)
		if got := strings.Join(keys, ","); got != "duration_ms,ip,method,path,status" {
			t.Errorf("fields = %s", got)
		}
		if requestctx.From(e.ctx).RequestID == "" || !trace.SpanContextFromContext(e.ctx).IsValid() {
			t.Error("access log ctx lacks request id or span")
		}
	})

	run("panic", func(t *testing.T, _ *tracetest.SpanRecorder) {
		res, b, _ := do(t, "GET", "/boom", "")
		expect(t, res, b, 500, "INTERNAL_ERROR", "internal server error")
		e := logs.find("panic")
		if e == nil {
			t.Fatal("no panic log")
		}
		hasStack := false
		e.rec.Attrs(func(a slog.Attr) bool { hasStack = hasStack || a.Key == "stack"; return true })
		if !hasStack {
			t.Error("panic log has no stack")
		}
	})

	run("fail_hides_cause", func(t *testing.T, rec *tracetest.SpanRecorder) {
		res, b, raw := do(t, "GET", "/fail", "")
		expect(t, res, b, 500, "INTERNAL_ERROR", "internal server error")
		if strings.Contains(raw, "db down") {
			t.Error("cause leaked to client")
		}
		if logs.find("request failed") == nil {
			t.Error("5xx not logged")
		}
		if s := rec.Ended(); len(s) != 1 || s[0].Status().Code != codes.Error || len(s[0].Events()) == 0 {
			t.Error("5xx not recorded on span")
		}
	})

	run("auth", func(t *testing.T, _ *tracetest.SpanRecorder) {
		res, b, _ := do(t, "GET", "/me", "")
		expect(t, res, b, 401, "UNAUTHORIZED", "")
		res, b, _ = do(t, "GET", "/me", "", "X-User-ID", "u1")
		expect(t, res, b, 200, "OK", "")
	})

	run("not_found", func(t *testing.T, _ *tracetest.SpanRecorder) {
		res, b, _ := do(t, "GET", "/nope", "")
		expect(t, res, b, 404, "NOT_FOUND", "Cannot GET /nope")
		if b.RequestID == "" {
			t.Error("404 without request_id")
		}
	})

	run("not_found_span", func(t *testing.T, rec *tracetest.SpanRecorder) {
		do(t, "GET", "/nope", "")
		spans := rec.Ended()
		if len(spans) != 1 {
			t.Fatalf("want 1 span, got %d", len(spans))
		}
		if spans[0].Name() != "GET" {
			t.Errorf("unmatched route span name = %q, want %q", spans[0].Name(), "GET")
		}
		for _, a := range spans[0].Attributes() {
			if a.Key == "http.route" {
				t.Errorf("unmatched route has http.route = %q", a.Value.Emit())
			}
		}
	})

	run("method_not_allowed", func(t *testing.T, _ *tracetest.SpanRecorder) {
		res, b, _ := do(t, "DELETE", "/list", "")
		expect(t, res, b, 405, "METHOD_NOT_ALLOWED", "")
	})

	run("bind", func(t *testing.T, _ *tracetest.SpanRecorder) {
		for _, c := range []struct{ body, ctype string }{
			{`{bad`, "application/json"},
			{``, "application/json"},
			{`name=a`, "text/plain"},
		} {
			res, b, _ := do(t, "POST", "/items", c.body, "Content-Type", c.ctype)
			expect(t, res, b, 400, "BAD_REQUEST", "invalid request body")
		}
		big := `{"name":"` + strings.Repeat("a", 4<<20) + `"}` // over the 4 MB body limit
		// Expect: the client waits for the answer before sending the body, so a server that
		// rejects early (Fiber) can answer without a broken pipe
		res, b, _ := do(t, "POST", "/items", big, "Content-Type", "application/json", "Expect", "100-continue")
		expect(t, res, b, 413, "REQUEST_TOO_LARGE", "")
		res, b, _ = do(t, "POST", "/items", `{}`, "Content-Type", "application/json")
		expect(t, res, b, 400, "BAD_REQUEST", "name: required")
		if len(b.Errors) != 1 || b.Errors[0] != (response.FieldError{Field: "name", Rule: "required"}) {
			t.Fatalf("errors = %+v", b.Errors)
		}
		res, b, _ = do(t, "POST", "/items", `{"name":"a"}`, "Content-Type", "application/json")
		expect(t, res, b, 201, "OK", "success")
	})

	run("list", func(t *testing.T, _ *tracetest.SpanRecorder) {
		_, b, _ := do(t, "GET", "/list", "")
		if b.Meta == nil || *b.Meta != (response.Meta{Page: 1, PerPage: 10, Total: 2}) {
			t.Fatalf("meta = %+v", b.Meta)
		}
	})
}

type entry struct {
	ctx context.Context
	rec slog.Record
}

// capture is a slog.Handler that keeps records with their context.
type capture struct {
	mu      sync.Mutex
	entries []entry
}

func (c *capture) Enabled(context.Context, slog.Level) bool { return true }
func (c *capture) WithAttrs([]slog.Attr) slog.Handler       { return c }
func (c *capture) WithGroup(string) slog.Handler            { return c }
func (c *capture) Handle(ctx context.Context, r slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, entry{ctx, r.Clone()})
	return nil
}

func (c *capture) reset() { c.mu.Lock(); c.entries = nil; c.mu.Unlock() }

func (c *capture) find(msg string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].rec.Message == msg {
			return &c.entries[i]
		}
	}
	return nil
}
