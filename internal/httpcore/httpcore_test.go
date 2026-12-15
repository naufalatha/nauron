package httpcore

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestRequestID(t *testing.T) {
	if got := RequestID("abc"); got != "abc" {
		t.Errorf("abc -> %q", got)
	}
	max := strings.Repeat("a", 128)
	if got := RequestID(max); got != max {
		t.Errorf("128 chars not kept")
	}
	long := strings.Repeat("a", 129)
	if got := RequestID(long); len(got) != 36 || got == long {
		t.Errorf("129 chars -> %q", got)
	}
	a, b := RequestID(""), RequestID("")
	if len(a) != 36 || a == b {
		t.Errorf("empty -> %q, %q", a, b)
	}
}

func TestEndSpanName(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	_, span := StartSpan(context.Background(), propagation.HeaderCarrier(http.Header{}), "GET", "/items/42")
	EndSpan(span, "GET", "/items/:id", 503)

	s := rec.Ended()[0]
	if s.Name() != "GET /items/:id" || s.Status().Code != codes.Error {
		t.Fatalf("name=%q status=%v", s.Name(), s.Status())
	}
	attrs := map[string]string{}
	for _, a := range s.Attributes() {
		attrs[string(a.Key)] = a.Value.Emit()
	}
	if attrs["http.route"] != "/items/:id" || attrs["http.response.status_code"] != "503" || attrs["url.path"] != "/items/42" || attrs["http.request.method"] != "GET" {
		t.Fatalf("attrs = %v", attrs)
	}
}

func TestFailureHidesCause(t *testing.T) {
	var buf bytes.Buffer
	e := Failure(context.Background(), slog.New(slog.NewJSONHandler(&buf, nil)), errors.New("db down"), "/x")
	if e.Status != 500 || e.Code != "INTERNAL_ERROR" || e.Message != "internal server error" {
		t.Fatalf("got %+v", e)
	}
	if !strings.Contains(buf.String(), `"msg":"request failed"`) {
		t.Fatalf("log = %s", buf.String())
	}
}

func TestNotFound(t *testing.T) {
	e := NotFound("GET", "/nope")
	if e.Status != 404 || e.Code != "NOT_FOUND" || e.Message != "Cannot GET /nope" {
		t.Fatalf("got %+v", e)
	}
	if e := MethodNotAllowed(); e.Status != 405 || e.Code != "METHOD_NOT_ALLOWED" || e.Message != "Method Not Allowed" {
		t.Fatalf("got %+v", e)
	}
}
