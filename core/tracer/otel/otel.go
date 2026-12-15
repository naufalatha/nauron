// Package otel sets up OpenTelemetry tracing with an OTLP/HTTP exporter. Every nauron adapter
// takes its spans from the global provider it installs. For a span of your own:
//
//	ctx, span := otel.Tracer("order-service").Start(ctx, "OrderService.Create") // go.opentelemetry.io/otel
//	defer span.End()
//
// The exporter also reads the standard OTEL_EXPORTER_OTLP_* variables, e.g.
// OTEL_EXPORTER_OTLP_HEADERS for a hosted backend's auth header.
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
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type config struct {
	serviceName string
	endpoint    string  // OTLP/HTTP collector host:port, e.g. "otel-collector:4318". Empty = no export.
	insecure    bool    // plain HTTP instead of HTTPS (in-cluster collector)
	traceRate   float64 // share of new traces kept, 0..1. Incoming sampled traces are always kept.
}

// Option configures NewTracer.
type Option func(*config)

// WithServiceName sets service.name on every span. Default "service".
func WithServiceName(name string) Option { return func(c *config) { c.serviceName = name } }

// WithEndpoint sets the OTLP/HTTP collector host:port, e.g. "otel-collector:4318".
// Empty (the default) exports nothing.
func WithEndpoint(endpoint string) Option { return func(c *config) { c.endpoint = endpoint } }

// WithInsecure sends plain HTTP instead of HTTPS (an in-cluster collector).
func WithInsecure(insecure bool) Option { return func(c *config) { c.insecure = insecure } }

// WithTraceRate keeps this share (0..1) of new traces. Default 1. Incoming sampled traces
// are always kept.
func WithTraceRate(rate float64) Option { return func(c *config) { c.traceRate = rate } }

// NewTracer installs the global tracer provider and W3C trace-context propagation, and
// returns a Tracer for the service. Call shutdown on exit to flush buffered spans.
// Without an endpoint it installs only the propagation and returns a no-op tracer, so local
// runs need no collector and an incoming traceparent still reaches outgoing calls and messages.
func NewTracer(ctx context.Context, opts ...Option) (t trace.Tracer, shutdown func(context.Context) error, err error) {
	cfg := config{serviceName: "service", traceRate: 1}
	for _, opt := range opts {
		opt(&cfg)
	}
	// always: a service without its own exporter must still pass the caller's trace along
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if cfg.endpoint == "" {
		return noop.NewTracerProvider().Tracer(""), func(context.Context) error { return nil }, nil
	}
	exOpts := []otlptracehttp.Option{otlptracehttp.WithEndpoint(cfg.endpoint)}
	if cfg.insecure {
		exOpts = append(exOpts, otlptracehttp.WithInsecure())
	}
	exp, err := otlptracehttp.New(ctx, exOpts...)
	if err != nil {
		return nil, nil, fmt.Errorf("otlp exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		// schemaless so it merges with resource.Default() whatever semconv version that uses
		sdktrace.WithResource(merge(resource.Default(), resource.NewSchemaless(semconv.ServiceName(cfg.serviceName)))),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.traceRate))),
	)
	otel.SetTracerProvider(tp)
	return tp.Tracer(cfg.serviceName), tp.Shutdown, nil
}

func merge(a, b *resource.Resource) *resource.Resource {
	r, err := resource.Merge(a, b)
	if err != nil {
		return b // only fails on conflicting schema URLs; b alone still names the service
	}
	return r
}
