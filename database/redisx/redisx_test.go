package redisx

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestNewUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := New(ctx, WithAddress("127.0.0.1:1")); err == nil {
		t.Fatal("want ping error")
	}
}

// Runs only with a real Redis: REDIS_TEST_ADDR=localhost:6379 go test ./... (in redisx)
func TestNewIntegration(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	c, err := New(context.Background(), WithAddress(addr), WithDB(1))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Options().DB != 1 {
		t.Fatalf("db = %d", c.Options().DB)
	}
}
