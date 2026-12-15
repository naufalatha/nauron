// Package gormx opens a GORM connection to Postgres and fails fast if it is unreachable.
// The raw *gorm.DB is returned: no wrapper methods. Every statement gets an OpenTelemetry
// span, and errors and slow queries are logged through slog (with trace_id/request_id when
// called with a context). Neither ever contains query values: only placeholders ($1).
package gormx

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type config struct {
	dsn         string
	maxIdle     int
	maxOpen     int
	maxLifetime time.Duration
	slow        time.Duration
}

// Option configures New.
type Option func(*config)

// WithDSN sets the connection string, URL or key=value form:
// "postgres://user:pass@host:5432/db?sslmode=disable".
// Default "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable".
func WithDSN(dsn string) Option { return func(c *config) { c.dsn = dsn } }

// WithConnectionPool sets the pool limits. Default 25 idle, 25 open, 30m lifetime: bounded,
// so a traffic spike cannot exhaust Postgres max_connections.
func WithConnectionPool(maxIdle, maxOpen int, maxLifetime time.Duration) Option {
	return func(c *config) { c.maxIdle, c.maxOpen, c.maxLifetime = maxIdle, maxOpen, maxLifetime }
}

// WithSlowThreshold logs queries slower than d as warnings. Default 200ms; 0 disables.
func WithSlowThreshold(d time.Duration) Option { return func(c *config) { c.slow = d } }

// New returns a connected *gorm.DB (pinged). Close it on shutdown with Close.
func New(ctx context.Context, opts ...Option) (*gorm.DB, error) {
	cfg := config{
		dsn:     "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable",
		maxIdle: 25, maxOpen: 25, maxLifetime: 30 * time.Minute,
		slow: 200 * time.Millisecond,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	db, err := gorm.Open(postgres.Open(cfg.dsn), &gorm.Config{
		Logger:               newLogger(slog.Default(), cfg.slow),
		DisableAutomaticPing: true, // we ping below, with ctx and after the pool is configured
	})
	if err != nil {
		return nil, fmt.Errorf("postgres open: %w", err) // pgx redacts the password
	}
	if err := db.Use(tracing{}); err != nil {
		return nil, fmt.Errorf("postgres tracing: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("postgres pool: %w", err)
	}
	sqlDB.SetMaxIdleConns(cfg.maxIdle)
	sqlDB.SetMaxOpenConns(cfg.maxOpen)
	sqlDB.SetConnMaxLifetime(cfg.maxLifetime)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("postgres ping: %w", err)
	}
	return db, nil
}

// Close closes the pool behind db. Pass it to Run as a closer: func() error { return gormx.Close(db) }.
func Close(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
