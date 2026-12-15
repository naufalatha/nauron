package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
)

func TestTransport(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()

	ctx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	ctx = requestctx.With(ctx, requestctx.Values{RequestID: "req-1"})
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/users?token=secret", nil)
	res, err := (&http.Client{Transport: Transport(nil)}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	parent.End()

	if got.Get(header.XRequestID) != "req-1" || got.Get("traceparent") == "" {
		t.Fatalf("headers = %v", got)
	}
	if req.Header.Get("traceparent") != "" {
		t.Fatal("caller's request was modified")
	}
	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("want 2 spans, got %d", len(spans))
	}
	s := spans[0]
	if s.Name() != "GET" || s.SpanKind() != trace.SpanKindClient || s.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Fatalf("span %q kind=%v parent=%v", s.Name(), s.SpanKind(), s.Parent())
	}
	for _, a := range s.Attributes() {
		if a.Key == "url.full" && a.Value.AsString() != srv.URL+"/users" {
			t.Fatalf("url.full = %q", a.Value.AsString())
		}
	}
	if s.Status().Code.String() != "Error" {
		t.Fatalf("418 must mark the client span as error, got %v", s.Status())
	}
}
