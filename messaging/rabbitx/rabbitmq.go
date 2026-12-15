// Package rabbitx is a thin RabbitMQ client: JSON publish, consume with ack/nack, queues that
// always come with a dead-letter queue so failed messages are never silently dropped,
// optional binding to a topic exchange, and optional delayed retries before the DLQ.
// Publish and Consume carry the OpenTelemetry trace in the message headers (traceparent),
// so a consumer's spans and logs continue the publisher's trace.
//
// shortcut: no auto-reconnect. When the connection drops, Consume returns an error and the
// service should exit so k8s/docker restarts it. Add a reconnect loop if restarts get too noisy.
package rabbitx

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel/codes"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
)

type Client struct {
	conn   *amqp.Connection
	pub    *amqp.Channel // publish channel; consumers get their own channel each
	closed chan *amqp.Error

	mu     sync.Mutex
	queues map[string]Queue // declared on this client; Consume reads the retry policy here
}

// Queue describes a queue for Declare. Only Name is required.
type Queue struct {
	Name       string
	Exchange   string // bind the queue to this durable topic exchange (declared too). Empty = default exchange only.
	RoutingKey string // binding key, topic patterns allowed ("order.*"). Empty = Name.

	// A failed message is retried MaxRetries times, each after RetryDelay (it waits in
	// "<name>.retry", a TTL queue), then goes to "<name>.dlq". 0 = straight to the DLQ.
	// RabbitMQ cannot change a queue's TTL in place: to change RetryDelay later, delete
	// "<name>.retry" first.
	MaxRetries int
	RetryDelay time.Duration
}

// retryHeader counts retries already done; it is still on the message when it reaches the DLQ.
const retryHeader = "x-retry-count"

// Handler processes one message. Return nil to ack; return an error to retry it (see
// Queue.MaxRetries) or send it to <queue>.dlq.
type Handler func(ctx context.Context, d amqp.Delivery) error

type config struct {
	url    string
	queues []Queue
}

// Option configures New.
type Option func(*config)

// WithURL sets the broker URL. Default "amqp://guest:guest@localhost:5672/".
func WithURL(url string) Option { return func(c *config) { c.url = url } }

// WithQueues declares these queues on connect (see Declare).
func WithQueues(qs ...Queue) Option { return func(c *config) { c.queues = append(c.queues, qs...) } }

// New dials RabbitMQ and declares the WithQueues queues.
func New(opts ...Option) (*Client, error) {
	cfg := config{url: "amqp://guest:guest@localhost:5672/"}
	for _, opt := range opts {
		opt(&cfg)
	}
	conn, err := amqp.Dial(cfg.url)
	if err != nil {
		return nil, fmt.Errorf("rabbitmq dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("rabbitmq channel: %w", err)
	}
	// confirm mode: Publish returns only once the broker has taken the message
	if err := ch.Confirm(false); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("rabbitmq confirm mode: %w", err)
	}
	// buffered: amqp091 blocks its shutdown path on unbuffered notify channels
	closed := ch.NotifyClose(make(chan *amqp.Error, 1))
	c := &Client{conn: conn, pub: ch, closed: closed, queues: map[string]Queue{}}
	for _, q := range cfg.queues {
		if err := c.Declare(q); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	return c, nil
}

// Closed receives an error when the publish channel dies (connection lost, or a
// channel-level error such as publishing to a missing exchange). After that every
// Publish fails, so the service should exit and be restarted. On a normal Close the
// channel is closed with no error (receive yields nil).
func (c *Client) Closed() <-chan *amqp.Error { return c.closed }

// Declare declares the durable queue q.Name and "<name>.dlq" (failed messages end up there
// instead of being lost or redelivered forever), plus "<name>.retry" when q.MaxRetries > 0, and
// binds q.Name to q.Exchange when set. Both binaries of a service should declare the same
// queues, so the publisher never sends to a missing queue and Consume knows the retry policy.
func (c *Client) Declare(q Queue) error {
	if q.MaxRetries > 0 && q.RetryDelay <= 0 {
		return fmt.Errorf("declare %s: MaxRetries needs a RetryDelay", q.Name)
	}
	if _, err := c.pub.QueueDeclare(q.Name+".dlq", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare %s.dlq: %w", q.Name, err)
	}
	_, err := c.pub.QueueDeclare(q.Name, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": q.Name + ".dlq",
	})
	if err != nil {
		return fmt.Errorf("declare %s: %w", q.Name, err)
	}
	if q.MaxRetries > 0 {
		// expired messages are dead-lettered back to the main queue: that is the delayed retry
		_, err := c.pub.QueueDeclare(q.Name+".retry", true, false, false, false, amqp.Table{
			"x-message-ttl":             q.RetryDelay.Milliseconds(),
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": q.Name,
		})
		if err != nil {
			return fmt.Errorf("declare %s.retry: %w", q.Name, err)
		}
	}
	if q.Exchange != "" {
		if err := c.DeclareExchange(q.Exchange); err != nil {
			return err
		}
		if err := c.pub.QueueBind(q.Name, cmp.Or(q.RoutingKey, q.Name), q.Exchange, false, nil); err != nil {
			return fmt.Errorf("bind %s to %s: %w", q.Name, q.Exchange, err)
		}
	}
	c.mu.Lock()
	c.queues[q.Name] = q
	c.mu.Unlock()
	return nil
}

// DeclareExchange declares a durable topic exchange. A service that only publishes events
// declares it so Publish never hits a missing exchange (which would kill the channel).
func (c *Client) DeclareExchange(name string) error {
	if err := c.pub.ExchangeDeclare(name, amqp.ExchangeTopic, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %s: %w", name, err)
	}
	return nil
}

// Publish sends msg as persistent JSON and waits for the broker to confirm it, so a nil
// error means the broker has the message (written to disk for a durable queue). The
// request id in ctx (requestctx) travels in the X-Request-ID header. Use exchange "" and
// routingKey = queue name to publish straight to a queue.
//
// A message that matches no queue (missing queue, or no binding on the exchange) is still
// confirmed and dropped: that is AMQP. Declare the queues on both sides to rule it out.
func (c *Client) Publish(ctx context.Context, exchange, routingKey string, msg any) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("mq marshal: %w", err)
	}
	ctx, span := startPublishSpan(ctx, exchange, routingKey)
	defer span.End()
	err = c.publish(ctx, exchange, routingKey, publishing(ctx, body))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "")
	}
	return err
}

func (c *Client) publish(ctx context.Context, exchange, routingKey string, p amqp.Publishing) error {
	conf, err := c.pub.PublishWithDeferredConfirmWithContext(ctx, exchange, routingKey, false, false, p)
	if err != nil {
		return err
	}
	acked, err := conf.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("publish confirm: %w", err)
	}
	if !acked {
		return errors.New("publish: broker rejected the message (nack)")
	}
	return nil
}

// Consume runs handler for each message on queue until ctx is cancelled (returns nil)
// or the connection/channel dies (returns an error). prefetch limits in-flight messages.
// A failed message is retried per the Queue given to Declare on this client, else dead-lettered.
func (c *Client) Consume(ctx context.Context, queue string, prefetch int, handler Handler) error {
	ch, err := c.conn.Channel()
	if err != nil {
		return fmt.Errorf("consume channel: %w", err)
	}
	defer ch.Close()
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}
	// confirms: the original is acked only after the broker has the retry copy
	if err := ch.Confirm(false); err != nil {
		return fmt.Errorf("confirm mode: %w", err)
	}
	c.mu.Lock()
	q := c.queues[queue]
	c.mu.Unlock()
	// not ConsumeWithContext: its basic.cancel on ctx.Done races our ch.Close for the same RPC
	// reply and can hang shutdown forever. Closing the channel cancels the consumer anyway.
	msgs, err := ch.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %s: %w", queue, err)
	}
	slog.Info("consumer started", "queue", queue)

	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-msgs:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("consume %s: delivery channel closed", queue)
			}
			process(ctx, ch, q, queue, d, handler)
		}
	}
}

// process runs handler for one delivery inside a consumer span, then acks, retries or
// dead-letters it.
func process(ctx context.Context, ch *amqp.Channel, q Queue, queue string, d amqp.Delivery, handler Handler) {
	ctx, span := startProcessSpan(ctx, queue, d)
	defer span.End()
	if id, _ := d.Headers[header.XRequestID].(string); id != "" {
		ctx = requestctx.With(ctx, requestctx.Values{RequestID: id})
	}
	err := safe(ctx, handler, d)
	if err == nil {
		_ = d.Ack(false)
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, "")
	if n := retryCount(d); n < q.MaxRetries {
		if retry(ctx, ch, queue, d, n+1) {
			slog.WarnContext(ctx, "message failed, will retry", "queue", queue, "retry", n+1, "of", q.MaxRetries, "err", err)
			_ = d.Ack(false)
			return
		}
	}
	slog.ErrorContext(ctx, "message failed, dead-lettered", "queue", queue, "err", err)
	_ = d.Nack(false, false)
}

// Close closes the publish channel and the connection. Closing an already-dead connection is not an error.
func (c *Client) Close() error {
	_ = c.pub.Close()
	if err := c.conn.Close(); err != nil && !errors.Is(err, amqp.ErrClosed) {
		return err
	}
	return nil
}

// retry puts a copy of d with retry count n on "<queue>.retry" and reports whether the
// broker confirmed it. ctx is only for logging: a retry must still go out while shutting down.
func retry(ctx context.Context, ch *amqp.Channel, queue string, d amqp.Delivery, n int) bool {
	conf, err := ch.PublishWithDeferredConfirm("", queue+".retry", false, false, retryPublishing(d, n))
	if err != nil {
		slog.ErrorContext(ctx, "publish retry", "queue", queue, "err", err)
		return false
	}
	return conf.Wait()
}

// retryCount reads retryHeader; missing or malformed counts as 0.
func retryCount(d amqp.Delivery) int {
	switch v := d.Headers[retryHeader].(type) {
	case int32:
		return int(v)
	case int64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// retryPublishing copies d with retryHeader = n. The original headers map is not modified.
func retryPublishing(d amqp.Delivery, n int) amqp.Publishing {
	h := make(amqp.Table, len(d.Headers)+1)
	for k, v := range d.Headers {
		h[k] = v
	}
	h[retryHeader] = int32(n)
	return amqp.Publishing{
		Headers:         h,
		ContentType:     d.ContentType,
		ContentEncoding: d.ContentEncoding,
		DeliveryMode:    amqp.Persistent,
		Priority:        d.Priority,
		CorrelationId:   d.CorrelationId,
		ReplyTo:         d.ReplyTo,
		MessageId:       d.MessageId,
		Timestamp:       d.Timestamp,
		Type:            d.Type,
		AppId:           d.AppId,
		Body:            d.Body,
	}
}

// safe runs h and turns a panic into an error, so a poison message is dead-lettered
// instead of crashing the service, getting redelivered and crashing it again forever.
func safe(ctx context.Context, h Handler, d amqp.Delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "consumer panic", "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, d)
}
