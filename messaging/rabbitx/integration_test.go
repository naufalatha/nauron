package rabbitx

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/requestctx"
)

// Runs only with a real broker: RABBITMQ_TEST_URL=amqp://guest:guest@localhost:5672/ go test ./... (in rabbitx)
func TestRetryThenDLQIntegration(t *testing.T) {
	url := os.Getenv("RABBITMQ_TEST_URL")
	if url == "" {
		t.Skip("RABBITMQ_TEST_URL not set")
	}
	name := "nauron-test-" + time.Now().Format("150405.000")
	q := Queue{Name: name, Exchange: name + ".events", RoutingKey: "thing.*", MaxRetries: 2, RetryDelay: 100 * time.Millisecond}
	c, err := New(WithURL(url), WithQueues(q))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	t.Cleanup(func() {
		for _, n := range []string{name, name + ".retry", name + ".dlq"} {
			_, _ = c.pub.QueueDelete(n, false, false, false)
		}
		_ = c.pub.ExchangeDelete(q.Exchange, false, false)
	})
	if err := c.Declare(Queue{Name: "bad", MaxRetries: 1}); err == nil {
		t.Fatal("MaxRetries without RetryDelay must fail")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	recorder(t)
	pubCtx, pubSpan := otel.Tracer("test").Start(ctx, "test")
	wantTrace := pubSpan.SpanContext().TraceID()
	pubCtx = requestctx.With(pubCtx, requestctx.Values{RequestID: "req-1"})
	var calls, sameTrace, sameReq atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- c.Consume(ctx, name, 1, func(hctx context.Context, _ amqp.Delivery) error {
			calls.Add(1)
			if trace.SpanContextFromContext(hctx).TraceID() == wantTrace {
				sameTrace.Add(1)
			}
			if requestctx.From(hctx).RequestID == "req-1" {
				sameReq.Add(1)
			}
			return errors.New("always fails")
		})
	}()

	if err := c.Publish(pubCtx, q.Exchange, "thing.created", map[string]int{"id": 1}); err != nil {
		t.Fatal(err)
	}

	// 1 attempt + 2 retries, then the message must sit in the DLQ with its retry count
	for {
		if d, ok, err := c.pub.Get(name+".dlq", true); err != nil {
			t.Fatal(err)
		} else if ok {
			if got := calls.Load(); got != 3 {
				t.Fatalf("handler calls = %d, want 3", got)
			}
			if sameTrace.Load() != 3 || sameReq.Load() != 3 {
				t.Fatalf("handler saw the publisher's trace %d and request id %d of 3 times", sameTrace.Load(), sameReq.Load())
			}
			if retryCount(d) != 2 || string(d.Body) != `{"id":1}` {
				t.Fatalf("dlq message: retries=%d body=%s", retryCount(d), d.Body)
			}
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("message never reached the DLQ (calls=%d)", calls.Load())
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Consume: %v", err)
	}
}
