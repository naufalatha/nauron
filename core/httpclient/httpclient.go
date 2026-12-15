// Package httpclient carries the request's trace and request id to the services it calls.
//
//	client := &http.Client{Transport: httpclient.Transport(nil), Timeout: 10 * time.Second}
//	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil) // ctx from the incoming request
//	res, err := client.Do(req)
//
// Each call gets a client span, and the request carries traceparent and X-Request-ID, so the
// next service continues the same trace and logs the same request id.
package httpclient

import (
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
)

const tracerName = "github.com/naufalatha/nauron/core/httpclient"

// Transport wraps base (nil = http.DefaultTransport).
func Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return transport{base}
}

type transport struct{ base http.RoundTripper }

// shortcut: the span ends when the response headers arrive, not when the body is read;
// wrap the body if body download time matters.
func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, span := otel.Tracer(tracerName).Start(r.Context(), r.Method,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			semconv.HTTPRequestMethodKey.String(r.Method),
			semconv.ServerAddress(r.URL.Hostname()),
			semconv.URLFull(r.URL.Scheme+"://"+r.URL.Host+r.URL.Path), // no query: it may hold secrets
		))
	defer span.End()

	r = r.Clone(ctx) // a RoundTripper must not change the caller's request
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(r.Header))
	if id := requestctx.From(ctx).RequestID; id != "" && r.Header.Get(header.XRequestID) == "" {
		r.Header.Set(header.XRequestID, id)
	}
	res, err := t.base.RoundTrip(r)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "")
		return nil, err
	}
	span.SetAttributes(semconv.HTTPResponseStatusCode(res.StatusCode))
	if res.StatusCode >= 400 {
		span.SetStatus(codes.Error, "")
	}
	return res, nil
}
