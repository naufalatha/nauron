package rabbitx

import (
	"context"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
)

const tracerName = "github.com/naufalatha/nauron/messaging/rabbitx"

// headerCarrier lets the OpenTelemetry propagator read and write message headers, so a
// trace continues from the publisher to the consumer (and through .retry/.dlq).
type headerCarrier amqp.Table

func (h headerCarrier) Get(key string) string {
	s, _ := h[key].(string)
	return s
}

func (h headerCarrier) Set(key, val string) { h[key] = val }

func (h headerCarrier) Keys() []string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	return keys
}

// startPublishSpan starts the producer span. dest is the exchange, or the queue when
// publishing straight to it (exchange "").
func startPublishSpan(ctx context.Context, exchange, routingKey string) (context.Context, trace.Span) {
	dest := exchange
	if dest == "" {
		dest = routingKey
	}
	return otel.Tracer(tracerName).Start(ctx, "publish "+dest,
		trace.WithSpanKind(trace.SpanKindProducer), trace.WithAttributes(attrs(dest, "send")...))
}

// startProcessSpan starts the consumer span, continuing the trace in d's headers (if any).
func startProcessSpan(ctx context.Context, queue string, d amqp.Delivery) (context.Context, trace.Span) {
	ctx = otel.GetTextMapPropagator().Extract(ctx, headerCarrier(d.Headers))
	return otel.Tracer(tracerName).Start(ctx, "process "+queue,
		trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attrs(queue, "process")...))
}

func attrs(dest, op string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("messaging.system", "rabbitmq"),
		attribute.String("messaging.destination.name", dest),
		attribute.String("messaging.operation.type", op),
	}
}

// publishing is a persistent JSON message whose headers carry the trace context and
// request id of ctx.
func publishing(ctx context.Context, body []byte) amqp.Publishing {
	h := amqp.Table{}
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier(h))
	if id := requestctx.From(ctx).RequestID; id != "" {
		h[header.XRequestID] = id // the worker's logs carry the request that caused them
	}
	return amqp.Publishing{
		Headers:      h,
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Timestamp:    time.Now(),
		Body:         body,
	}
}
