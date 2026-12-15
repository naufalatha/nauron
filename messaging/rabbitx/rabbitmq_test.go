package rabbitx

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestSafe(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")

	if err := safe(ctx, func(context.Context, amqp.Delivery) error { return nil }, amqp.Delivery{}); err != nil {
		t.Fatalf("ok handler: got %v", err)
	}
	if err := safe(ctx, func(context.Context, amqp.Delivery) error { return boom }, amqp.Delivery{}); !errors.Is(err, boom) {
		t.Fatalf("error handler: got %v", err)
	}
	if err := safe(ctx, func(context.Context, amqp.Delivery) error { panic("bad msg") }, amqp.Delivery{}); err == nil || err.Error() != "panic: bad msg" {
		t.Fatalf("panic handler: got %v", err)
	}
}

func TestRetryCount(t *testing.T) {
	for _, tc := range []struct {
		h    amqp.Table
		want int
	}{
		{nil, 0},
		{amqp.Table{retryHeader: int32(2)}, 2},
		{amqp.Table{retryHeader: int64(3)}, 3},
		{amqp.Table{retryHeader: 4}, 4},
		{amqp.Table{retryHeader: "5"}, 0}, // malformed counts as a first failure
	} {
		if got := retryCount(amqp.Delivery{Headers: tc.h}); got != tc.want {
			t.Errorf("retryCount(%v) = %d, want %d", tc.h, got, tc.want)
		}
	}
}

func TestRetryPublishing(t *testing.T) {
	orig := amqp.Table{"tenant": "a", retryHeader: int32(1), "traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}
	d := amqp.Delivery{Headers: orig, ContentType: "application/json", MessageId: "m1", Body: []byte(`{"id":1}`)}
	p := retryPublishing(d, 2)

	if p.Headers[retryHeader] != int32(2) || p.Headers["tenant"] != "a" || p.Headers["traceparent"] != orig["traceparent"] {
		t.Fatalf("headers = %v", p.Headers)
	}
	if orig[retryHeader] != int32(1) {
		t.Fatal("original headers modified")
	}
	if p.DeliveryMode != amqp.Persistent || p.ContentType != d.ContentType || p.MessageId != "m1" || string(p.Body) != string(d.Body) {
		t.Fatalf("message not copied: %+v", p)
	}
	if err := p.Headers.Validate(); err != nil {
		t.Fatalf("headers rejected by amqp: %v", err)
	}
}
