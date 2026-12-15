package gormx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestLoggerTrace(t *testing.T) {
	var buf bytes.Buffer
	l := newLogger(slog.New(slog.NewJSONHandler(&buf, nil)), 100*time.Millisecond)
	q := func() (string, int64) { return "SELECT 1", 1 }
	ctx := context.Background()

	for _, tc := range []struct {
		name  string
		l     gormlogger.Interface
		begin time.Time
		err   error
		want  string // substring of the log line; "" = nothing logged
	}{
		{"fast ok", l, time.Now(), nil, ""},
		{"not found", l, time.Now(), gorm.ErrRecordNotFound, ""},
		{"error", l, time.Now(), errors.New("boom"), `"msg":"sql failed"`},
		{"slow", l, time.Now().Add(-time.Second), nil, `"msg":"slow sql"`},
		{"info mode", l.LogMode(gormlogger.Info), time.Now(), nil, `"sql":"SELECT 1"`},
		{"silent", l.LogMode(gormlogger.Silent), time.Now(), errors.New("boom"), ""},
	} {
		buf.Reset()
		tc.l.Trace(ctx, tc.begin, q, tc.err)
		if got := buf.String(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: log = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestNewUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := New(ctx, WithDSN("postgres://u:s3cret@127.0.0.1:1/app?connect_timeout=1"))
	if err == nil {
		t.Fatal("want ping error")
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("password leaked: %v", err)
	}
}

// Runs only with a real database: POSTGRES_TEST_URL=postgres://... go test ./... (in gormx)
func TestNewIntegration(t *testing.T) {
	dsn := os.Getenv("POSTGRES_TEST_URL")
	if dsn == "" {
		t.Skip("POSTGRES_TEST_URL not set")
	}
	db, err := New(context.Background(), WithDSN(dsn), WithConnectionPool(2, 3, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer Close(db)
	if _, ok := db.Config.Plugins["nauron:tracing"]; !ok {
		t.Fatal("tracing plugin not installed")
	}
	var n int
	if err := db.Raw("select 1").Scan(&n).Error; err != nil || n != 1 {
		t.Fatalf("select 1: n=%d err=%v", n, err)
	}
	sqlDB, _ := db.DB()
	if got := sqlDB.Stats().MaxOpenConnections; got != 3 {
		t.Fatalf("max open = %d, want 3", got)
	}
}
