package rabbitx

import (
	"context"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
)

func recorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	return rec
}

func TestCarrierRoundTrip(t *testing.T) {
	rec := recorder(t)
	ctx, parent := startPublishSpan(context.Background(), "", "orders")
	h := amqp.Table{}
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier(h))
	parent.End()

	_, child := startProcessSpan(context.Background(), "orders", amqp.Delivery{Headers: h})
	child.End()

	spans := rec.Ended()
	p, c := spans[0], spans[1]
	if c.SpanContext().TraceID() != p.SpanContext().TraceID() || c.Parent().SpanID() != p.SpanContext().SpanID() {
		t.Fatalf("consumer span not a child of the publish span")
	}
	if c.Name() != "process orders" || c.SpanKind() != trace.SpanKindConsumer {
		t.Fatalf("consumer span = %q %v", c.Name(), c.SpanKind())
	}
}

func TestProcessSpanNilHeaders(t *testing.T) {
	rec := recorder(t)
	_, s := startProcessSpan(context.Background(), "q", amqp.Delivery{})
	s.End()
	got := rec.Ended()[0]
	if got.Name() != "process q" || !got.SpanContext().TraceID().IsValid() || got.Parent().IsValid() {
		t.Fatalf("span = %q parent=%v", got.Name(), got.Parent())
	}
}

func TestPublishSpanName(t *testing.T) {
	rec := recorder(t)
	_, s := startPublishSpan(context.Background(), "", "orders")
	s.End()
	_, s = startPublishSpan(context.Background(), "events", "user.created")
	s.End()
	spans := rec.Ended()
	if spans[0].Name() != "publish orders" || spans[0].SpanKind() != trace.SpanKindProducer || spans[1].Name() != "publish events" {
		t.Fatalf("names = %q, %q", spans[0].Name(), spans[1].Name())
	}
	attrs := map[string]string{}
	for _, a := range spans[1].Attributes() {
		attrs[string(a.Key)] = a.Value.Emit()
	}
	if attrs["messaging.system"] != "rabbitmq" || attrs["messaging.destination.name"] != "events" || attrs["messaging.operation.type"] != "send" {
		t.Fatalf("attrs = %v", attrs)
	}
}

func TestPublishingCarriesTraceparent(t *testing.T) {
	recorder(t)
	ctx, s := startPublishSpan(context.Background(), "", "orders")
	defer s.End()
	p := publishing(ctx, []byte(`{}`))
	if tp, _ := p.Headers["traceparent"].(string); tp == "" {
		t.Fatalf("headers = %v", p.Headers)
	}
	if err := p.Headers.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishingCarriesRequestID(t *testing.T) {
	ctx := requestctx.With(context.Background(), requestctx.Values{RequestID: "req-1"})
	if got := publishing(ctx, nil).Headers[header.XRequestID]; got != "req-1" {
		t.Fatalf("X-Request-ID = %v", got)
	}
	if _, ok := publishing(context.Background(), nil).Headers[header.XRequestID]; ok {
		t.Fatal("no request id in ctx must add no header")
	}
}
