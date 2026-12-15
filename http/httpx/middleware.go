// Package httpx gives net/http and chi services the same request handling as fiberx and
// ginx: request id, tracing, request context, access log, panic recovery, /health and the
// JSON envelope. Middleware are func(http.Handler) http.Handler, so they plug into chi,
// http.ServeMux or anything else built on net/http.
//
//	r := chi.NewRouter()
//	r.Use(httpx.Middleware(log, httpx.WithRoute(func(r *http.Request) string {
//	    return chi.RouteContext(r.Context()).RoutePattern()
//	})))
//	r.NotFound(httpx.NotFound)
//	r.MethodNotAllowed(httpx.MethodNotAllowed)
//	r.With(httpx.AuthUser()).Get("/me", h.Me)
//	server.Run(ctx, &http.Server{Addr: ":8080", Handler: r}, closers...)
package httpx

import (
	"bufio"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/propagation"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/health"
	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

type config struct {
	route func(*http.Request) string
	probe *health.Probe
}

// Option configures Middleware and Tracing.
type Option func(*config)

// WithRoute sets how the matched route pattern is read, for span names ("GET /users/{id}").
// The default reads http.Request.Pattern, set by http.ServeMux. For chi pass
// func(r *http.Request) string { return chi.RouteContext(r.Context()).RoutePattern() }.
func WithRoute(fn func(*http.Request) string) Option { return func(c *config) { c.route = fn } }

// WithReadiness serves GET /ready from probe: 200 while its checks pass, 503 once they fail
// or shutdown has started. Pass it to Middleware.
func WithReadiness(probe *health.Probe) Option { return func(c *config) { c.probe = probe } }

func newConfig(opts []Option) config {
	c := config{route: func(r *http.Request) string {
		_, path, found := strings.Cut(r.Pattern, " ") // "GET /items/{id}" -> "/items/{id}"
		if !found {
			return r.Pattern
		}
		return path
	}}
	for _, o := range opts {
		o(&c)
	}
	return c
}

// Middleware is the standard chain, in order: RequestID, Tracing, Context, Logger, Recover.
// It also answers GET /health itself, and GET /ready when given WithReadiness.
func Middleware(log *slog.Logger, opts ...Option) func(http.Handler) http.Handler {
	cfg := newConfig(opts)
	chain := []func(http.Handler) http.Handler{RequestID(), Tracing(opts...), Context(), Logger(log), Recover(), inner(cfg)}
	return func(next http.Handler) http.Handler {
		for i := len(chain) - 1; i >= 0; i-- {
			next = chain[i](next)
		}
		return next
	}
}

// inner sits right above the router: it serves the probes and records the matched route
// from the request the router saw (http.ServeMux sets Pattern on that request only).
func inner(cfg config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == httpcore.HealthPath {
				OK(w, r, map[string]string{"status": "ok"})
				return
			}
			if cfg.probe != nil && r.Method == http.MethodGet && r.URL.Path == health.ReadyPath {
				status, body := cfg.probe.Ready(r.Context())
				body.RequestID = requestctx.From(r.Context()).RequestID
				writeJSON(w, status, body)
				return
			}
			sw := wrap(w)
			next.ServeHTTP(sw, r)
			sw.route = cfg.route(r)
		})
	}
}

// RequestID keeps the incoming X-Request-ID or generates a UUID, and echoes it in the response.
func RequestID() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := wrap(w)
			sw.Header().Set(header.XRequestID, httpcore.RequestID(r.Header.Get(header.XRequestID)))
			next.ServeHTTP(sw, r)
		})
	}
}

// Tracing starts a server span per request named by route ("GET /users/{id}"), continuing
// an incoming W3C traceparent. Without tracer/otel set up the global tracer is a no-op.
func Tracing(opts ...Option) func(http.Handler) http.Handler {
	cfg := newConfig(opts)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if httpcore.IsProbe(r.URL.Path) {
				next.ServeHTTP(w, r) // probes would flood the trace backend
				return
			}
			sw := wrap(w)
			ctx, span := httpcore.StartSpan(r.Context(), propagation.HeaderCarrier(r.Header), r.Method, r.URL.Path)
			r = r.WithContext(ctx)
			next.ServeHTTP(sw, r)
			route := sw.route
			if route == "" {
				route = cfg.route(r)
			}
			httpcore.EndSpan(span, r.Method, route, sw.code())
		})
	}
}

// Context puts request id, X-User-ID and Accept-Language into the request context, so the
// layers below read requestctx.From(ctx) instead of HTTP headers.
func Context() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			v := httpcore.Values(w.Header().Get(header.XRequestID), // set by RequestID
				r.Header.Get(header.XUserID), r.Header.Get(header.AcceptLanguage))
			next.ServeHTTP(w, r.WithContext(requestctx.With(r.Context(), v)))
		})
	}
}

// Logger writes one JSON access log line per request (not the probes).
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := wrap(w)
			next.ServeHTTP(sw, r)
			if httpcore.IsProbe(r.URL.Path) {
				return
			}
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			httpcore.LogAccess(r.Context(), log, r.Method, r.URL.Path, sw.code(), time.Since(start), ip)
		})
	}
}

// Recover turns a panic into a 500 envelope and logs the stack. If the handler had already
// started the response, it can only be cut short: the access log and span record a 500.
func Recover() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := wrap(w)
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec) // net/http's own signal to abort the response
					}
					if sw.written() {
						// the client already has the headers; the log and span still see the failure
						_ = httpcore.Recovered(r.Context(), rec)
						sw.status = http.StatusInternalServerError
						return
					}
					Fail(sw, r, httpcore.Recovered(r.Context(), rec))
				}
			}()
			next.ServeHTTP(sw, r)
		})
	}
}

// AuthUser rejects requests without X-User-ID (401). The API gateway authenticates and
// sets the header; it must also strip it from client requests.
func AuthUser() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requestctx.From(r.Context()).UserID == "" {
				Fail(w, r, response.Unauthorized("unauthorized"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// statusWriter records the status for the access log and span, and ignores a second
// WriteHeader. One instance is shared by the whole chain.
type statusWriter struct {
	http.ResponseWriter
	status int
	route  string
}

func wrap(w http.ResponseWriter) *statusWriter {
	if sw, ok := w.(*statusWriter); ok {
		return sw
	}
	return &statusWriter{ResponseWriter: w}
}

func (w *statusWriter) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status) // informational (103 Early Hints): the final status still follows
		return
	}
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer (Flush, deadlines...).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush and Hijack keep the writer usable for SSE and websocket libraries that type-assert
// http.Flusher / http.Hijacker instead of using http.ResponseController.
func (w *statusWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *statusWriter) code() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *statusWriter) written() bool { return w.status != 0 }
