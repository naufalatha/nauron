// Package tracer is the tracing interface services depend on. tracer/otel implements it
// with OpenTelemetry; NewNoopTracer is for tests and for running without a collector.
//
// HTTP requests get a span from middleware.Tracing (installed by server.New) and
// logger.New adds trace_id/span_id to every *Context log call.
package tracer

import (
	"context"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// Tracer starts spans. End every span: defer span.End().
//
//	ctx, span := t.Start(ctx, "UserService.Create")
//	defer span.End()
type Tracer interface {
	Start(ctx context.Context, name string, opts ...trace.SpanStartOption) (context.Context, trace.Span)
}

// Config is filled by the With* options.
type Config struct {
	ServiceName string
	Endpoint    string  // OTLP/HTTP collector host:port, e.g. "otel-collector:4318". Empty = tracing off.
	Insecure    bool    // plain HTTP instead of HTTPS (in-cluster collector)
	TraceRate   float64 // share of new traces kept, 0..1. Default 1. Incoming sampled traces are always kept.
}

// Option configures a Tracer implementation.
type Option func(*Config)

func WithServiceName(name string) Option  { return func(c *Config) { c.ServiceName = name } }
func WithEndpoint(endpoint string) Option { return func(c *Config) { c.Endpoint = endpoint } }
func WithInsecure(insecure bool) Option   { return func(c *Config) { c.Insecure = insecure } }
func WithTraceRate(rate float64) Option   { return func(c *Config) { c.TraceRate = rate } }

// NewNoopTracer returns a Tracer that records nothing; spans still carry a parent from ctx.
func NewNoopTracer() Tracer { return noop.NewTracerProvider().Tracer("") }
