package otel

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/tracer"
)

func TestNewTracerDisabled(t *testing.T) {
	before := otel.GetTracerProvider()
	tr, shutdown, err := NewTracer(context.Background(), tracer.WithServiceName("svc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if otel.GetTracerProvider() != before {
		t.Fatal("empty endpoint must not install a provider")
	}
	if _, span := tr.Start(context.Background(), "x"); span.SpanContext().IsValid() {
		t.Fatal("disabled tracing produced a real span")
	}
}

func TestNewTracerEnabled(t *testing.T) {
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	// the exporter dials lazily, so no collector is needed until spans are flushed
	tr, shutdown, err := NewTracer(context.Background(),
		tracer.WithServiceName("svc"), tracer.WithEndpoint("127.0.0.1:1"), tracer.WithInsecure(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider); !ok {
		t.Fatalf("provider = %T", otel.GetTracerProvider())
	}
	ctx, span := tr.Start(context.Background(), "parent")
	_, child := tr.Start(ctx, "child")
	if !span.SpanContext().IsSampled() || child.SpanContext().TraceID() != span.SpanContext().TraceID() {
		t.Fatal("child not in parent's trace, or not sampled with default rate 1")
	}
	if len(otel.GetTextMapPropagator().Fields()) == 0 {
		t.Fatal("propagator not installed")
	}
	child.End()
	span.End()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_ = shutdown(ctx) // export fails (no collector); we only check it returns
}
