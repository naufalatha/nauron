// Package fiberx builds a Fiber app with the standard middleware, error envelope and
// graceful shutdown, so every service behaves the same at the HTTP edge.
//
// Middleware are decorators (Handler) that wrap the next handler. Global ones run for
// every request; group and per-route ones wrap only their routes:
//
//	srv := fiberx.New(fiberx.WithName(name), fiberx.WithLogger(log))
//	v1 := srv.Group("/api/v1")
//	v1.Handle(fiber.MethodGet, "/me", h.Me, middleware.AuthUser())
package fiberx

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/health"
	"github.com/naufalatha/nauron/http/fiberx/middleware"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// Handler decorates a fiber.Handler: it runs code before and/or after calling next.
// Every func in fiberx/middleware is one.
type Handler func(next fiber.Handler) fiber.Handler

type Server struct {
	*RouteGroup // Handle and Group at the root
	app         *fiber.App
}

type settings struct {
	name       string
	log        *slog.Logger
	decorators []Handler
	probe      *health.Probe
}

// Option configures New.
type Option func(*settings)

// WithName sets the app name. Default "service".
func WithName(name string) Option { return func(s *settings) { s.name = name } }

// WithLogger sets the logger for access and error logs. Default slog.Default(). Use the one
// from logger.New: it adds request_id and trace_id from the request context.
func WithLogger(log *slog.Logger) Option { return func(s *settings) { s.log = log } }

// WithReadiness serves GET /ready from probe: 200 while its checks pass, 503 once they fail
// or shutdown has started.
func WithReadiness(probe *health.Probe) Option { return func(s *settings) { s.probe = probe } }

// WithGlobalDecorator adds decorators that run for every request, after the defaults.
func WithGlobalDecorator(decs ...Handler) Option {
	return func(s *settings) { s.decorators = append(s.decorators, decs...) }
}

// New returns a server whose every request gets, in order: X-Request-ID, an OpenTelemetry
// span, request values in c.Context() (requestctx), a JSON access log, panic
// recovery, and the response envelope for errors. GET /health is always there, GET /ready
// with WithReadiness.
func New(opts ...Option) *Server {
	cfg := settings{name: "service", log: slog.Default()}
	for _, opt := range opts {
		opt(&cfg)
	}
	log := cfg.log
	app := fiber.New(fiber.Config{
		AppName: cfg.name,
		// shortcut: fixed limits; add an option when a service needs long uploads/streams
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			return fail(c, log, err)
		},
	})
	s := &Server{RouteGroup: &RouteGroup{router: app}, app: app}
	s.Use(middleware.RequestID(), middleware.Tracing(), middleware.Context(), middleware.Logger(log), middleware.Recover())
	s.Use(cfg.decorators...)
	app.Get(httpcore.HealthPath, func(c fiber.Ctx) error { return OK(c, fiber.Map{"status": "ok"}) })
	if p := cfg.probe; p != nil {
		app.Get(health.ReadyPath, func(c fiber.Ctx) error {
			status, body := p.Ready(c.Context())
			body.RequestID = c.GetRespHeader(header.XRequestID)
			return c.Status(status).JSON(body)
		})
	}
	return s
}

// Use adds global decorators: they run for every request, unmatched routes (404) included.
// Call it before registering routes; Fiber runs handlers in registration order.
func (s *Server) Use(decs ...Handler) {
	next := func(c fiber.Ctx) error { return c.Next() }
	for _, d := range decs {
		s.app.Use(d(next))
	}
}

// App returns the underlying Fiber app, e.g. for app.Test in tests.
func (s *Server) App() *fiber.App { return s.app }

// RouteGroup registers routes under a prefix, wrapped in the group's decorators.
type RouteGroup struct {
	router     fiber.Router
	decorators []Handler
}

// Group returns a sub-group under prefix. Its decorators run after the parent's.
func (g *RouteGroup) Group(prefix string, decs ...Handler) *RouteGroup {
	return &RouteGroup{
		router:     g.router.Group(prefix),
		decorators: append(append([]Handler{}, g.decorators...), decs...),
	}
}

// Handle registers h for method and path (fiber.MethodGet, ...). Group decorators run
// first, then decs in the order given. The returned router can name the route: .Name("x").
func (g *RouteGroup) Handle(method, path string, h fiber.Handler, decs ...Handler) fiber.Router {
	all := append(append([]Handler{}, g.decorators...), decs...)
	for i := len(all) - 1; i >= 0; i-- {
		h = all[i](h)
	}
	return g.router.Add([]string{method}, path, h)
}

// Run serves on addr until ctx is done, then shuts down gracefully (10s) and runs
// closers in order (close MQ, Redis, DB... here). Returns listen/close errors joined.
func (s *Server) Run(ctx context.Context, addr string, closers ...func() error) error {
	listenErr := make(chan error, 1)
	go func() { listenErr <- s.app.Listen(addr, fiber.ListenConfig{DisableStartupMessage: true}) }()
	slog.Info("server started", "addr", addr)

	var errs []error
	select {
	case err := <-listenErr:
		errs = append(errs, err) // failed to bind, etc.
	case <-ctx.Done():
		slog.Info("shutting down")
		errs = append(errs, s.app.ShutdownWithTimeout(10*time.Second))
	}
	for _, c := range closers {
		errs = append(errs, c())
	}
	return errors.Join(errs...)
}
