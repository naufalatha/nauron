package gormx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type user struct {
	ID    int
	Email string
}

// dryDB builds SQL without a database: DryRun runs the callbacks but never executes.
func dryDB(t *testing.T, log gormlogger.Interface) (*gorm.DB, *tracetest.SpanRecorder) {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Use(tracing{}); err != nil {
		t.Fatal(err)
	}
	return db, rec
}

func attrs(s sdktrace.ReadOnlySpan) map[string]string {
	m := map[string]string{}
	for _, a := range s.Attributes() {
		m[string(a.Key)] = a.Value.Emit()
	}
	return m
}

func TestSpanQueryNoValues(t *testing.T) {
	db, rec := dryDB(t, gormlogger.Discard)
	db.WithContext(context.Background()).Where("email = ?", "secret@x.io").First(&user{})

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("want 1 span, got %d", len(spans))
	}
	a := attrs(spans[0])
	if spans[0].Name() != "SELECT users" || a["db.system.name"] != "postgresql" || a["db.operation.name"] != "SELECT" || a["db.collection.name"] != "users" {
		t.Fatalf("name=%q attrs=%v", spans[0].Name(), a)
	}
	if !strings.Contains(a["db.query.text"], "$1") {
		t.Errorf("query text = %q", a["db.query.text"])
	}
	for k, v := range a {
		if strings.Contains(v, "secret@x.io") {
			t.Errorf("value leaked in %s", k)
		}
	}
}

func TestSpanRawStatement(t *testing.T) {
	db, rec := dryDB(t, gormlogger.Discard)
	db.Exec("UPDATE users SET name = ? WHERE id = ?", "xval", 1)

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("want 1 span, got %d", len(spans))
	}
	a := attrs(spans[0])
	if !strings.HasPrefix(spans[0].Name(), "UPDATE") || !strings.Contains(a["db.query.text"], "$1") {
		t.Fatalf("name=%q attrs=%v", spans[0].Name(), a)
	}
	for k, v := range a {
		if strings.Contains(v, "xval") {
			t.Errorf("value leaked in %s", k)
		}
	}
}

func TestSpanRawMultiline(t *testing.T) {
	db, rec := dryDB(t, gormlogger.Discard)
	db.Exec("\n  delete\n\tFROM users WHERE id = ?", 1)

	spans := rec.Ended()
	if len(spans) != 1 || spans[0].Name() != "DELETE" {
		t.Fatalf("spans = %v", spans)
	}
}

func TestNotFoundIsNotError(t *testing.T) {
	db, rec := dryDB(t, gormlogger.Discard)
	// DryRun never reaches the database, so fake its answer right before our after hook
	if err := db.Callback().Query().After("gorm:query").Before("nauron:after_query").
		Register("test:not_found", func(d *gorm.DB) { d.Error = gorm.ErrRecordNotFound }); err != nil {
		t.Fatal(err)
	}
	db.First(&user{})
	if s := rec.Ended(); len(s) != 1 || s[0].Status().Code != codes.Unset {
		t.Fatalf("spans = %v", s)
	}
}

func TestLoggerHidesValues(t *testing.T) {
	var buf bytes.Buffer
	db, _ := dryDB(t, newLogger(slog.New(slog.NewJSONHandler(&buf, nil)), 0).LogMode(gormlogger.Info))
	db.Where("email = ?", "secret@x.io").First(&user{})
	if !strings.Contains(buf.String(), `"msg":"sql"`) || !strings.Contains(buf.String(), "$1") {
		t.Fatalf("no sql log with placeholder: %s", buf.String())
	}
	if strings.Contains(buf.String(), "secret@x.io") {
		t.Fatalf("value logged: %s", buf.String())
	}
}

// Postgres messages and details can quote the input ("invalid input syntax for type uuid:
// \"...\"", "Key (email)=(...) already exists"): telemetry keeps only SQLSTATE and names.
func TestPgErrorTextNotInTelemetry(t *testing.T) {
	var buf bytes.Buffer
	db, rec := dryDB(t, newLogger(slog.New(slog.NewJSONHandler(&buf, nil)), 0))
	pgErr := &pgconn.PgError{Code: "22P02", Message: `invalid input syntax for type uuid: "secret@x.io"`}
	if err := db.Callback().Query().After("gorm:query").Before("nauron:after_query").
		Register("test:pg_error", func(d *gorm.DB) { _ = d.AddError(pgErr) }); err != nil {
		t.Fatal(err)
	}
	err := db.Where("email = ?", "secret@x.io").First(&user{}).Error

	var got *pgconn.PgError
	if !errors.As(err, &got) || got.Code != "22P02" {
		t.Fatalf("caller must still get the *pgconn.PgError, got %v", err)
	}
	if strings.Contains(buf.String(), "secret@x.io") || !strings.Contains(buf.String(), "22P02") {
		t.Errorf("log: %s", buf.String())
	}
	s := rec.Ended()[0]
	if s.Status().Code != codes.Error {
		t.Errorf("span status = %v", s.Status())
	}
	for _, e := range s.Events() {
		for _, a := range e.Attributes {
			if strings.Contains(a.Value.Emit(), "secret@x.io") {
				t.Errorf("span event %s leaks the value: %s", a.Key, a.Value.Emit())
			}
		}
	}
}
