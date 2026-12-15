// Package httpcore is the logic every nauron HTTP adapter (fiberx, httpx, ginx) shares, so
// they log, trace and answer the same way. Not public API, but adapters of an older version
// can be built against a newer core (Go picks the highest core version required), so changes
// here are additive only: never change or remove an exported identifier or its behaviour.
package httpcore

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/naufalatha/nauron/core/health"
	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/core/validate"
)

// HealthPath is served by every adapter and neither traced nor access-logged.
const HealthPath = health.LivePath

// IsProbe reports whether path is a liveness or readiness probe, which adapters neither
// trace nor access-log: probes would flood the trace backend and the logs.
func IsProbe(path string) bool { return path == health.LivePath || path == health.ReadyPath }

// TracerName is the instrumentation scope of the HTTP server spans.
const TracerName = "github.com/naufalatha/nauron"

// RequestID keeps a client-supplied id of 1..128 chars, else returns a new UUIDv4.
func RequestID(incoming string) string {
	if incoming != "" && len(incoming) <= 128 { // client-supplied: cap what reaches logs and responses
		return incoming
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// StartSpan starts the server span for a request, continuing an incoming W3C traceparent.
// Its final name and status are set by EndSpan once the route is known.
func StartSpan(ctx context.Context, c propagation.TextMapCarrier, method, path string) (context.Context, trace.Span) {
	ctx = otel.GetTextMapPropagator().Extract(ctx, c)
	return otel.Tracer(TracerName).Start(ctx, method,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(semconv.HTTPRequestMethodKey.String(method), semconv.URLPath(path)))
}

// EndSpan names the span "<method> <route>", records route and status (5xx = error) and ends
// it. route "" (no route matched) names the span by method only, without http.route.
func EndSpan(span trace.Span, method, route string, status int) {
	if route == "" {
		span.SetName(method)
	} else {
		span.SetName(method + " " + route)
		span.SetAttributes(semconv.HTTPRoute(route))
	}
	span.SetAttributes(semconv.HTTPResponseStatusCode(status))
	if status >= 500 {
		span.SetStatus(codes.Error, "")
	}
	span.End()
}

// Values builds the request values the adapters put in the request context.
func Values(requestID, userID, acceptLanguage string) requestctx.Values {
	return requestctx.Values{RequestID: requestID, UserID: userID, Language: requestctx.Language(acceptLanguage)}
}

// LogAccess writes the one access log line per request.
func LogAccess(ctx context.Context, log *slog.Logger, method, path string, status int, d time.Duration, ip string) {
	log.InfoContext(ctx, "http", "method", method, "path", path, "status", status, "duration_ms", d.Milliseconds(), "ip", ip)
}

// Recovered logs a recovered panic with its stack and returns the 500 to answer with.
func Recovered(ctx context.Context, r any) *response.Error {
	slog.ErrorContext(ctx, "panic", "panic", r, "stack", string(debug.Stack()))
	return response.Internal(fmt.Errorf("panic: %v", r))
}

// Failure converts err for the client; a 5xx is also recorded on the span and logged.
func Failure(ctx context.Context, log *slog.Logger, err error, path string) *response.Error {
	e := response.From(err)
	if e.Status >= 500 {
		trace.SpanFromContext(ctx).RecordError(err)
		log.ErrorContext(ctx, "request failed", "err", err, "path", path)
	}
	return e
}

// OKBody is the success envelope.
func OKBody(data any, meta *response.Meta, requestID string) response.Body {
	return response.Body{Success: true, Code: "OK", Message: "success", Data: data, Meta: meta, RequestID: requestID}
}

// ErrorBody is the failure envelope.
func ErrorBody(e *response.Error, requestID string) response.Body {
	return response.Body{Code: e.Code, Message: e.Message, RequestID: requestID, Errors: e.Fields}
}

// NotFound is the answer for an unknown route (same text as Fiber's).
func NotFound(method, path string) *response.Error {
	return response.NewError(http.StatusNotFound, "NOT_FOUND", "Cannot "+method+" "+path)
}

// MethodNotAllowed is the answer for a known path with another method.
func MethodNotAllowed() *response.Error {
	return response.NewError(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method Not Allowed")
}

// MaxBodyBytes caps the body Bind reads: 4 MB, Fiber's default.
//
// shortcut: fixed; add an option when a service needs larger uploads.
const MaxBodyBytes = 4 << 20

// BindJSON decodes r's JSON body into v and checks its `validate` tags. A body that is not
// JSON, missing or malformed is a 400 "invalid request body", one over MaxBodyBytes a 413.
func BindJSON(r *http.Request, v any) error {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return response.BadRequest("invalid request body")
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, MaxBodyBytes)).Decode(v); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return response.NewError(http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "Request Entity Too Large")
		}
		return response.BadRequest("invalid request body")
	}
	return validate.Struct(v)
}

// CodeFor maps a framework error's status to an envelope code.
func CodeFor(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "BAD_REQUEST"
	case http.StatusUnauthorized:
		return "UNAUTHORIZED"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusMethodNotAllowed:
		return "METHOD_NOT_ALLOWED"
	case http.StatusRequestEntityTooLarge:
		return "REQUEST_TOO_LARGE"
	case http.StatusTooManyRequests:
		return "TOO_MANY_REQUESTS"
	}
	if status >= 500 {
		return "INTERNAL_ERROR"
	}
	return "ERROR"
}
