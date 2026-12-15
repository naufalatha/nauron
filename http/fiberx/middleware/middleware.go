// Package middleware holds the standard HTTP decorators. Each returns a
// func(next fiber.Handler) fiber.Handler, i.e. a fiberx.Handler. fiberx.New installs
// RequestID, Tracing, Context, Logger and Recover for every request; add AuthUser per
// route or group.
package middleware

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// RequestID keeps the incoming X-Request-ID or generates a UUID, and echoes it in the response.
func RequestID() func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			c.Set(header.XRequestID, httpcore.RequestID(c.Get(header.XRequestID)))
			return next(c)
		}
	}
}

// Tracing starts a server span per request named by route ("GET /users/:id"), continuing
// an incoming W3C traceparent. Without tracer/otel set up the global tracer is a no-op.
func Tracing() func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			if c.Path() == httpcore.HealthPath {
				return next(c) // probes would flood the trace backend
			}
			// copies: Fiber reuses these buffers, and spans are exported after the request
			ctx, span := httpcore.StartSpan(c.UserContext(), carrier{c}, utils.CopyString(c.Method()), utils.CopyString(c.Path()))
			c.SetUserContext(ctx)
			err := next(c) // Logger runs inside and already ran the error handler, so the status is final
			// the matched pattern, known only after routing; unmatched requests end on a Use
			// route, which says nothing about the request
			route := c.Route().Path
			if c.Locals(unmatchedKey) != nil {
				route = ""
			}
			httpcore.EndSpan(span, c.Method(), route, c.Response().StatusCode())
			return err
		}
	}
}

// Context puts request id, X-User-ID and Accept-Language into c.UserContext(), so the
// layers below read requestctx.From(ctx) instead of HTTP headers.
func Context() func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			c.SetUserContext(requestctx.With(c.UserContext(), httpcore.Values(
				c.GetRespHeader(header.XRequestID), // set by RequestID
				c.Get(header.XUserID), c.Get(header.AcceptLanguage))))
			return next(c)
		}
	}
}

// Logger writes one JSON access log line per request (not /health). It runs the app's
// error handler itself, so the logged status is the one the client gets.
func Logger(log *slog.Logger) func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			start := time.Now()
			if err := next(c); err != nil {
				if routerMiss(err) {
					c.Locals(unmatchedKey, true) // read by Tracing, which runs around Logger
				}
				if herr := c.App().ErrorHandler(c, err); herr != nil {
					_ = c.SendStatus(fiber.StatusInternalServerError)
				}
			}
			if c.Path() == httpcore.HealthPath {
				return nil
			}
			httpcore.LogAccess(c.UserContext(), log, c.Method(), c.Path(), c.Response().StatusCode(), time.Since(start), c.IP())
			return nil
		}
	}
}

// Recover turns a panic into a 500 envelope and logs the stack.
func Recover() func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = httpcore.Recovered(c.UserContext(), r)
				}
			}()
			return next(c)
		}
	}
}

// AuthUser rejects requests without X-User-ID (401). The API gateway authenticates and
// sets the header; it must also strip it from client requests.
func AuthUser() func(fiber.Handler) fiber.Handler {
	return func(next fiber.Handler) fiber.Handler {
		return func(c *fiber.Ctx) error {
			if requestctx.From(c.UserContext()).UserID == "" {
				return response.Unauthorized("unauthorized")
			}
			return next(c)
		}
	}
}

const unmatchedKey = "nauron:unmatched"

// routerMiss reports whether err is Fiber's own answer for a request no route matched.
func routerMiss(err error) bool {
	var fe *fiber.Error
	if !errors.As(err, &fe) {
		return false
	}
	return fe == fiber.ErrMethodNotAllowed || (fe.Code == fiber.StatusNotFound && strings.HasPrefix(fe.Message, "Cannot "))
}

// carrier adapts request headers to propagation.TextMapCarrier.
type carrier struct{ c *fiber.Ctx }

func (h carrier) Get(key string) string { return h.c.Get(key) }
func (h carrier) Set(key, val string)   { h.c.Request().Header.Set(key, val) }
func (h carrier) Keys() []string {
	keys := make([]string, 0, 16)
	for k := range h.c.GetReqHeaders() {
		keys = append(keys, k)
	}
	return keys
}
