// Package elasticx connects the typed Elasticsearch v8 client and fails fast if the
// cluster is unreachable. The raw *es.TypedClient is returned: no wrapper methods.
// Every request gets an OpenTelemetry span; request bodies are not recorded.
package elasticx

import (
	"context"
	"fmt"

	es "github.com/elastic/go-elasticsearch/v8"
)

// Option configures New.
type Option func(*es.Config)

// WithAddresses sets the node URLs. Default "http://localhost:9200".
func WithAddresses(addrs ...string) Option { return func(c *es.Config) { c.Addresses = addrs } }

// WithBasicAuth sets the username and password.
func WithBasicAuth(username, password string) Option {
	return func(c *es.Config) { c.Username, c.Password = username, password }
}

// New returns a connected typed client (pinged).
func New(ctx context.Context, opts ...Option) (*es.TypedClient, error) {
	cfg := es.Config{Addresses: []string{"http://localhost:9200"}}
	for _, opt := range opts {
		opt(&cfg)
	}
	// one span per request on the global tracer provider; false = search bodies (values) not recorded
	cfg.Instrumentation = es.NewOpenTelemetryInstrumentation(nil, false)
	c, err := es.NewTypedClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("elasticsearch client: %w", err)
	}
	ok, err := c.Ping().IsSuccess(ctx)
	if err != nil || !ok {
		return nil, fmt.Errorf("elasticsearch ping %v: ok=%v err=%v", cfg.Addresses, ok, err)
	}
	return c, nil
}
