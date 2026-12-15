// Package redisx connects a Redis client and fails fast if Redis is unreachable.
// The raw *goredis.Client is returned on purpose: no wrapper methods to keep in sync.
// Every command gets an OpenTelemetry span, without its arguments.
package redisx

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/extra/redisotel/v9"
	goredis "github.com/redis/go-redis/v9"
)

// Option configures New.
type Option func(*goredis.Options)

// WithAddress sets host:port. Default "localhost:6379".
func WithAddress(addr string) Option { return func(o *goredis.Options) { o.Addr = addr } }

// WithPassword sets the AUTH password.
func WithPassword(password string) Option { return func(o *goredis.Options) { o.Password = password } }

// WithDB selects the database index. Default 0.
func WithDB(db int) Option { return func(o *goredis.Options) { o.DB = db } }

// New returns a connected Redis client (pinged).
func New(ctx context.Context, opts ...Option) (*goredis.Client, error) {
	o := &goredis.Options{Addr: "localhost:6379"}
	for _, opt := range opts {
		opt(o)
	}
	c := goredis.NewClient(o)
	if err := instrument(c); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("redis tracing: %w", err)
	}
	if err := c.Ping(ctx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("redis ping %s: %w", o.Addr, err)
	}
	return c, nil
}

// instrument adds a client span per command. The command's arguments (values) are not recorded.
func instrument(c *goredis.Client) error {
	return redisotel.InstrumentTracing(c, redisotel.WithDBStatement(false))
}

// Nil is returned by Get when the key does not exist: errors.Is(err, redisx.Nil).
const Nil = goredis.Nil
