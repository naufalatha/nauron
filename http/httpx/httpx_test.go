package httpx_test

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/health"
	"github.com/naufalatha/nauron/http/httpx"
)

func serve(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestServeMuxPattern(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) { httpx.OK(w, r, r.PathValue("id")) })
	h := httpx.Middleware(slog.New(slog.DiscardHandler))(mux)
	serve(h, "GET", "/items/7")
	if s := rec.Ended(); len(s) != 1 || s[0].Name() != "GET /items/{id}" {
		t.Fatalf("spans = %v", s)
	}
}

func TestPanicAfterWrite(t *testing.T) {
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.DiscardHandler)) })

	h := httpx.Middleware(slog.Default())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("x"))
		panic("late")
	}))
	w := serve(h, "GET", "/x")
	if w.Code != 200 || w.Body.String() != "x" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"panic"`) {
		t.Fatalf("panic not logged: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"status":500`) {
		t.Fatalf("access log must record the failure as 500: %s", logs.String())
	}
}

func TestEarlyHintsKeepFinalStatus(t *testing.T) {
	var logs bytes.Buffer
	h := httpx.Middleware(slog.New(slog.NewJSONHandler(&logs, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusTeapot)
	}))
	serve(h, "GET", "/x") // httptest.ResponseRecorder keeps the 103 as Code; net/http sends both
	if !strings.Contains(logs.String(), `"status":418`) {
		t.Fatalf("log = %s", logs.String())
	}
}

func TestNoWriteIs200(t *testing.T) {
	var logs bytes.Buffer
	h := httpx.Middleware(slog.New(slog.NewJSONHandler(&logs, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	serve(h, "GET", "/x")
	if !strings.Contains(logs.String(), `"status":200`) {
		t.Fatalf("log = %s", logs.String())
	}
}

type hijackWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

// SSE and websocket libraries type-assert the writer, so the chain must not hide these.
func TestFlushAndHijackPassThrough(t *testing.T) {
	h := httpx.Middleware(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("writer is not an http.Flusher")
		}
		f.Flush()
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("writer is not an http.Hijacker")
		}
		_, _, _ = hj.Hijack()
	}))
	w := &hijackWriter{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if !w.Flushed || w.Code != 200 || !w.hijacked {
		t.Fatalf("flushed=%v code=%d hijacked=%v", w.Flushed, w.Code, w.hijacked)
	}
}

func TestReadiness(t *testing.T) {
	life, stop := context.WithCancel(context.Background())
	var logs bytes.Buffer
	probe := health.New(life, map[string]health.Check{"db": func(context.Context) error { return nil }})
	h := httpx.Middleware(slog.New(slog.NewJSONHandler(&logs, nil)), httpx.WithReadiness(probe))(http.NotFoundHandler())
	if w := serve(h, "GET", "/ready"); w.Code != 200 || !strings.Contains(w.Body.String(), `"db":"ok"`) {
		t.Fatalf("ready: %d %s", w.Code, w.Body)
	}
	stop()
	if w := serve(h, "GET", "/ready"); w.Code != 503 {
		t.Fatalf("after shutdown: %d %s", w.Code, w.Body)
	}
	if logs.Len() != 0 {
		t.Fatalf("probes must not be access-logged: %s", logs.String())
	}
}
