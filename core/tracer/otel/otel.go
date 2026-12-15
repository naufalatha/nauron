// Package otel implements tracer.Tracer with OpenTelemetry and an OTLP/HTTP exporter.
package otel

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	"github.com/naufalatha/nauron/core/tracer"
)

// NewTracer installs the global tracer provider and W3C trace-context propagation, and
// returns a Tracer for the service. Call shutdown on exit to flush buffered spans.
// Without an endpoint it installs only the propagation and returns tracer.NewNoopTracer(),
// so local runs need no collector and an incoming traceparent still reaches outgoing
// calls and messages.
func NewTracer(ctx context.Context, opts ...tracer.Option) (t tracer.Tracer, shutdown func(context.Context) error, err error) {
	cfg := tracer.Config{ServiceName: "service", TraceRate: 1}
	for _, opt := range opts {
		opt(&cfg)
	}
	// always: a service without its own exporter must still pass the caller's trace along
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if cfg.Endpoint == "" {
		return tracer.NewNoopTracer(), func(context.Context) error { return nil }, nil
	}
	exOpts := []otlptracehttp.Option{otlptracehttp.WithEndpoint(cfg.Endpoint)}
	if cfg.Insecure {
		exOpts = append(exOpts, otlptracehttp.WithInsecure())
	}
	exp, err := otlptracehttp.New(ctx, exOpts...)
	if err != nil {
		return nil, nil, fmt.Errorf("otlp exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		// schemaless so it merges with resource.Default() whatever semconv version that uses
		sdktrace.WithResource(merge(resource.Default(), resource.NewSchemaless(semconv.ServiceName(cfg.ServiceName)))),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.TraceRate))),
	)
	otel.SetTracerProvider(tp)
	return tp.Tracer(cfg.ServiceName), tp.Shutdown, nil
}

func merge(a, b *resource.Resource) *resource.Resource {
	r, err := resource.Merge(a, b)
	if err != nil {
		return b // only fails on conflicting schema URLs; b alone still names the service
	}
	return r
}
