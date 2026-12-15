// Package ginx gives gin services the same request handling as fiberx and httpx: request
// id, tracing, request context, access log, panic recovery, /health, 404/405 and the JSON
// envelope.
//
//	e := gin.New()
//	ginx.Setup(e, log)
//	e.GET("/me", ginx.AuthUser(), h.Me)
//	server.Run(ctx, &http.Server{Addr: ":8080", Handler: e}, closers...)
package ginx

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/propagation"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// Setup installs the standard chain on e, in order RequestID, Tracing, Context, Logger,
// Recover, answers unknown routes (404) and wrong methods (405) with the envelope, and
// registers GET /health. Call it before registering routes.
func Setup(e *gin.Engine, log *slog.Logger) {
	e.Use(RequestID(), Tracing(), Context(), Logger(log), Recover())
	e.HandleMethodNotAllowed = true
	e.NoRoute(func(c *gin.Context) { Fail(c, httpcore.NotFound(c.Request.Method, c.Request.URL.Path)) })
	e.NoMethod(func(c *gin.Context) { Fail(c, httpcore.MethodNotAllowed()) })
	e.GET(httpcore.HealthPath, func(c *gin.Context) { OK(c, gin.H{"status": "ok"}) })
}

// RequestID keeps the incoming X-Request-ID or generates a UUID, and echoes it in the response.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header(header.XRequestID, httpcore.RequestID(c.GetHeader(header.XRequestID)))
		c.Next()
	}
}

// Tracing starts a server span per request named by route ("GET /users/:id"), continuing
// an incoming W3C traceparent. Without tracer/otel set up the global tracer is a no-op.
func Tracing() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == httpcore.HealthPath {
			c.Next() // probes would flood the trace backend
			return
		}
		ctx, span := httpcore.StartSpan(c.Request.Context(), propagation.HeaderCarrier(c.Request.Header), c.Request.Method, c.Request.URL.Path)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		httpcore.EndSpan(span, c.Request.Method, c.FullPath(), c.Writer.Status())
	}
}

// Context puts request id, X-User-ID and Accept-Language into c.Request.Context(), so the
// layers below read requestctx.From(ctx) instead of HTTP headers.
func Context() gin.HandlerFunc {
	return func(c *gin.Context) {
		v := httpcore.Values(c.Writer.Header().Get(header.XRequestID), // set by RequestID
			c.GetHeader(header.XUserID), c.GetHeader(header.AcceptLanguage))
		c.Request = c.Request.WithContext(requestctx.With(c.Request.Context(), v))
		c.Next()
	}
}

// Logger writes one JSON access log line per request (not /health).
func Logger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if c.Request.URL.Path == httpcore.HealthPath {
			return
		}
		// RemoteIP, not ClientIP: forwarded headers are client-controlled unless proxies are configured
		httpcore.LogAccess(c.Request.Context(), log, c.Request.Method, c.Request.URL.Path, c.Writer.Status(), time.Since(start), c.RemoteIP())
	}
}

// Recover turns a panic into a 500 envelope (unless the handler already wrote) and logs the stack.
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec) // net/http's own signal to abort the response
				}
				Fail(c, httpcore.Recovered(c.Request.Context(), rec))
			}
		}()
		c.Next()
	}
}

// AuthUser rejects requests without X-User-ID (401). The API gateway authenticates and
// sets the header; it must also strip it from client requests.
func AuthUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		if requestctx.From(c.Request.Context()).UserID == "" {
			Fail(c, response.Unauthorized("unauthorized"))
			return
		}
		c.Next()
	}
}
