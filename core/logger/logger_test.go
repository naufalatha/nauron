package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/requestctx"
)

func TestContextFields(t *testing.T) {
	var buf bytes.Buffer
	log := newLogger(&buf, "svc", "info")

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(requestctx.With(context.Background(), requestctx.Values{RequestID: "r1"}), sc)
	log.With("k", "v").InfoContext(ctx, "hi")

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"service": "svc", "k": "v", "request_id": "r1",
		"trace_id": sc.TraceID().String(), "span_id": sc.SpanID().String(),
	} {
		if got[k] != want {
			t.Errorf("%s = %v, want %q", k, got[k], want)
		}
	}

	buf.Reset()
	log.Info("plain")
	if bytes.Contains(buf.Bytes(), []byte("trace_id")) || bytes.Contains(buf.Bytes(), []byte("request_id")) {
		t.Errorf("no-ctx log has ctx fields: %s", buf.String())
	}
}

func TestLevel(t *testing.T) {
	var buf bytes.Buffer
	newLogger(&buf, "svc", "warn").Info("dropped")
	if buf.Len() != 0 {
		t.Fatalf("info logged at warn level: %s", buf.String())
	}
}
