// Package logger builds the standard structured JSON logger (log/slog).
package logger

import (
	"context"
	"io"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/requestctx"
)

// New returns a JSON logger tagged with the service name and sets it as slog's default.
// level: debug | info | warn | error (anything else falls back to info).
//
// Log with the *Context methods (log.InfoContext(ctx, ...)) to get request_id, trace_id
// and span_id from ctx on the line.
func New(service, level string) *slog.Logger {
	log := newLogger(os.Stdout, service, level)
	slog.SetDefault(log)
	return log
}

func newLogger(w io.Writer, service, level string) *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(level)) // invalid -> zero value = info
	return slog.New(ctxHandler{slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lvl})}).
		With("service", service)
}

// ctxHandler adds request_id (requestctx) and trace_id/span_id (OpenTelemetry) from the context.
type ctxHandler struct{ slog.Handler }

func (h ctxHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := requestctx.From(ctx).RequestID; id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h ctxHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return ctxHandler{h.Handler.WithAttrs(as)}
}
func (h ctxHandler) WithGroup(name string) slog.Handler { return ctxHandler{h.Handler.WithGroup(name)} }
