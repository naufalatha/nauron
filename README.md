# nauron

A Go toolkit for backend microservices. It gives every service the same foundation: HTTP setup, one JSON response format, logging, tracing, config, and ready clients for Postgres, Redis, Elasticsearch and RabbitMQ.

nauron is a toolkit, not a framework. Use only the modules you need and keep your own project layout.

To start a new service quickly, use [nauron-go-template](https://github.com/naufalatha/nauron-go-template): a working API and worker built on nauron.

## Features

- **HTTP for Fiber and chi/net/http.** Both behave the same:
  - Every request gets a request ID, a trace span and one access log line.
  - Panics are recovered.
  - `/health` and `/ready` probes are served.
- **One JSON response format** for success and errors. Internal errors are never sent to clients.
- **Request validation** with `validate` struct tags. A 400 lists the fields that failed.
- **Request context.** Request ID, user ID and language are read from the headers once, then come from `ctx`.
- **JSON logs** that carry `request_id` and `trace_id` automatically.
- **OpenTelemetry tracing** across HTTP, SQL, Redis, Elasticsearch, RabbitMQ and outgoing HTTP calls. One trace follows a request through every service.
- **Postgres** (GORM), **Redis**, **Elasticsearch** and **RabbitMQ** clients, checked at startup. RabbitMQ comes with retries and a dead-letter queue.
- **No sensitive data in telemetry.** Query values never reach logs or traces.
- **Graceful shutdown** and config from environment variables.

## Modules

Each module has its own `go.mod`, so you only download what you use. **Use the same version for every nauron module.**

| Module | Import path | What it gives you |
|---|---|---|
| core | `github.com/naufalatha/nauron` | `core/config`, `core/logger`, `core/response`, `core/validate`, `core/requestctx`, `core/health`, `core/httpclient`, `core/tracer/otel`, `core/server` |
| fiberx | `.../nauron/http/fiberx` | Fiber v3 server with middleware, response writers and graceful shutdown |
| httpx | `.../nauron/http/httpx` | Middleware and response writers for chi and net/http |
| gormx | `.../nauron/database/gormx` | Postgres via GORM |
| redisx | `.../nauron/database/redisx` | Redis (go-redis v9) |
| elasticx | `.../nauron/database/elasticx` | Elasticsearch v8 typed client |
| rabbitx | `.../nauron/messaging/rabbitx` | RabbitMQ publish and consume, with retries and DLQ |

## Install

Requires Go 1.26 or newer.

```bash
go get github.com/naufalatha/nauron@latest github.com/naufalatha/nauron/http/fiberx@latest
```

Add other modules the same way, for example `.../database/gormx@latest`.

**Upgrading from v0.7:**
- fiberx is now on Fiber v3. Handlers take `fiber.Ctx` instead of `*fiber.Ctx`, and `c.UserContext()` becomes `c.Context()`.
- `fiberx.Bind` accepts JSON only.
- `core/tracer` is removed: use `otel.WithEndpoint` and the other options from `core/tracer/otel`.
- ginx is removed; gin services stay on v0.7.x.

## Quick start

```go
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/gofiber/fiber/v3"

	"github.com/naufalatha/nauron/core/config"
	"github.com/naufalatha/nauron/core/logger"
	"github.com/naufalatha/nauron/http/fiberx"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log := logger.New("hello", config.String("LOG_LEVEL", "info"))

	srv := fiberx.New(fiberx.WithName("hello"), fiberx.WithLogger(log))
	srv.Group("/api/v1").Handle(fiber.MethodGet, "/ping", func(c fiber.Ctx) error {
		return fiberx.OK(c, fiber.Map{"pong": true})
	})

	if err := srv.Run(ctx, ":"+config.String("PORT", "8080")); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
```

```bash
curl localhost:8080/api/v1/ping
# {"success":true,"code":"OK","message":"success","data":{"pong":true},"request_id":"6f1c..."}
```

## Usage

### Responses and errors (`response`)

Every endpoint answers with the same JSON:

```json
{ "success": true,  "code": "OK",        "message": "success",        "data": {}, "meta": {"page": 1, "per_page": 20, "total": 95}, "request_id": "..." }
{ "success": false, "code": "NOT_FOUND", "message": "user not found", "request_id": "..." }
```

Return a `*response.Error` and the adapter writes the error response:

```go
return response.NotFound("user not found") // also BadRequest, Unauthorized, Forbidden, Conflict

// your own business error
var ErrBalance = response.NewError(422, "INSUFFICIENT_BALANCE", "balance too low")
return ErrBalance.Wrap(err) // the cause is logged, never sent to the client
```

Any other error becomes a 500 `"internal server error"`. The real error is logged and recorded on the trace.

Writers per adapter:

| | Fiber (`fiberx`) | chi, net/http (`httpx`) |
|---|---|---|
| 200 | `fiberx.OK(c, data)` | `httpx.OK(w, r, data)` |
| 201 | `fiberx.Created(c, data)` | `httpx.Created(w, r, data)` |
| 200 + paging | `fiberx.List(c, data, meta)` | `httpx.List(w, r, data, meta)` |
| error | `return err` | `httpx.Fail(w, r, err)` |
| read body | `fiberx.Bind(c, &req)` | `httpx.Bind(r, &req)` |

### Validation (`validate`)

`Bind` reads the JSON body and checks the `validate` tags ([go-playground/validator](https://github.com/go-playground/validator)):

```go
type createUserReq struct {
	Email string `json:"email" validate:"required,email"`
	Name  string `json:"name"  validate:"required,max=100"`
}

var req createUserReq
if err := fiberx.Bind(c, &req); err != nil {
	return err
}
```

A failed check is a 400 that lists the fields, so a client can mark them on its form:

```json
{ "success": false, "code": "BAD_REQUEST", "message": "email: email; name: max=100", "request_id": "...",
  "errors": [{"field": "email", "rule": "email"}, {"field": "name", "rule": "max", "param": "100"}] }
```

A missing or broken body is a 400 `"invalid request body"`, and a body over 4 MB is a 413. For path or query parameters, fill the struct yourself and call `validate.Struct(&req)`.

### HTTP with Fiber (`fiberx`)

```go
srv := fiberx.New(fiberx.WithName("user-service"), fiberx.WithLogger(log))

v1 := srv.Group("/api/v1")
v1.Handle(fiber.MethodGet, "/users/:id", h.Get)

me := v1.Group("/me", middleware.AuthUser()) // routes that need a logged-in user
me.Handle(fiber.MethodGet, "", h.Me)

return srv.Run(ctx, ":8080", bus.Close, rdb.Close) // on shutdown: finish requests, then close these in order
```

Middleware are functions of type `func(next fiber.Handler) fiber.Handler`. Add them globally (`fiberx.WithGlobalDecorator`), per group (`Group(prefix, mw...)`) or per route (`Handle(method, path, h, mw...)`). In tests, call `srv.App().Test(req)`.

### HTTP with chi or net/http (`httpx`)

```go
r := chi.NewRouter()
r.Use(httpx.Middleware(log, httpx.WithRoute(func(r *http.Request) string {
	return chi.RouteContext(r.Context()).RoutePattern() // names traces after the route
})))
r.NotFound(httpx.NotFound)
r.MethodNotAllowed(httpx.MethodNotAllowed)
r.Get("/api/v1/users/{id}", h.Get)
r.With(httpx.AuthUser()).Get("/api/v1/me", h.Me)

srv := &http.Server{Addr: ":8080", Handler: r, ReadHeaderTimeout: 10 * time.Second}
return server.Run(ctx, srv, bus.Close, rdb.Close) // core/server: graceful shutdown
```

With `http.ServeMux`, no `WithRoute` is needed. Register `mux.HandleFunc("/", httpx.NotFound)` for 404s.

### Health and readiness (`health`)

- `/health` is always served and only says the process is running.
- `/ready` also checks your dependencies, and fails as soon as shutdown starts, so the load balancer stops sending traffic first.

```go
probe := health.New(ctx, map[string]health.Check{ // ctx: the one cancelled on SIGTERM
	"postgres": sqlDB.PingContext,                 // sqlDB, _ := db.DB()
	"redis":    func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
})
srv := fiberx.New(fiberx.WithReadiness(probe)) // chi: httpx.Middleware(log, httpx.WithReadiness(probe))
```

A worker without an HTTP server serves the probes on its own port: `go http.ListenAndServe(":8081", probe)`.

On Kubernetes, point the liveness probe at `/health` and the readiness probe at `/ready`, and add a short `preStop` sleep (`sleep 5`) so traffic stops before the server does.

### Request context (`requestctx`)

The middleware reads `X-Request-ID`, `X-User-ID` and `Accept-Language` once. Your code reads them from `ctx`:

```go
v := requestctx.From(ctx) // v.RequestID, v.UserID, v.Language
```

In workers and tests, set them yourself: `ctx = requestctx.With(ctx, requestctx.Values{UserID: "u1"})`.

> **Security:** `X-User-ID` is trusted as sent. Your API gateway must authenticate the user and remove this header from client requests. `AuthUser()` answers 401 when it is missing.

### Logging (`logger`)

```go
log := logger.New("user-service", config.String("LOG_LEVEL", "info")) // also becomes slog's default
log.InfoContext(ctx, "user created", "id", u.ID)
// {"level":"INFO","msg":"user created","service":"user-service","id":"42","request_id":"...","trace_id":"...","span_id":"..."}
```

Use the `*Context` methods (`InfoContext`, `ErrorContext`, …) so each line carries the request and trace IDs.

### Tracing (`tracer/otel`, `httpclient`)

Turn tracing on once at startup. After that, HTTP requests, queries, Redis commands, Elasticsearch requests and RabbitMQ messages all get spans on their own:

```go
_, shutdown, err := otel.NewTracer(ctx,
	otel.WithServiceName("user-service"),
	otel.WithEndpoint(config.String("OTEL_ENDPOINT", "")), // e.g. "otel-collector:4318"; empty = off
	otel.WithInsecure(true),                               // plain HTTP to the collector
)
if err != nil {
	return err
}
defer shutdown(context.Background()) // sends the remaining spans
```

It works with any OTLP backend: Grafana Tempo, Jaeger, Elastic APM, and others. For a hosted backend that needs an auth header, set `OTEL_EXPORTER_OTLP_HEADERS`.

To add a span of your own:

```go
ctx, span := otel.Tracer("user-service").Start(ctx, "UserService.Create") // go.opentelemetry.io/otel
defer span.End()
```

To call another service over HTTP, use `httpclient.Transport`. The call gets its own span, and the other service continues the same trace and request ID:

```go
client := &http.Client{Transport: httpclient.Transport(nil), Timeout: 10 * time.Second}
req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://order-service/api/v1/orders", nil)
res, err := client.Do(req)
```

**Metrics:** nauron sends none of its own. Enable the [spanmetrics connector](https://github.com/open-telemetry/opentelemetry-collector-contrib/tree/main/connector/spanmetricsconnector) in your OpenTelemetry Collector or Grafana Alloy. It turns the spans into request rate, error and latency metrics for Prometheus.

### Postgres (`gormx`)

```go
db, err := gormx.New(ctx,
	gormx.WithDSN(config.Must("DATABASE_URL")),       // postgres://user:pass@host:5432/db?sslmode=disable
	gormx.WithConnectionPool(10, 25, 30*time.Minute), // idle, open, lifetime
)
if err != nil {
	return err
}
defer gormx.Close(db)

err = db.WithContext(ctx).First(&user, "id = ?", id).Error
```

It returns a plain `*gorm.DB`. Every query gets a span. Failed queries and queries slower than 200ms (change with `WithSlowThreshold`) are logged. Query values are never logged or traced.

### Redis (`redisx`)

```go
rdb, err := redisx.New(ctx, redisx.WithAddress(config.Must("REDIS_ADDR")), redisx.WithPassword(config.String("REDIS_PASSWORD", "")))

name, err := rdb.Get(ctx, key).Result()
if errors.Is(err, redisx.Nil) {
	// key not found
}
```

It returns a plain `*redis.Client`. Every command gets a span, without its arguments.

### Elasticsearch (`elasticx`)

```go
es, err := elasticx.New(ctx, elasticx.WithAddresses("http://localhost:9200"), elasticx.WithBasicAuth(user, pass))

res, err := es.Search().Index("products").Q("name:shoe").Do(ctx)
```

It returns the typed v8 client. Every request gets a span, without the search body.

### RabbitMQ (`rabbitx`)

```go
bus, err := rabbitx.New(
	rabbitx.WithURL(config.Must("RABBITMQ_URL")),
	rabbitx.WithQueues(rabbitx.Queue{
		Name:       "search.product-updated",
		Exchange:   "catalog",         // optional topic exchange
		RoutingKey: "product.updated", // default: Name
		MaxRetries: 3,                 // then the message moves to <name>.dlq
		RetryDelay: 10 * time.Second,
	}),
)
if err != nil {
	return err
}
defer bus.Close()

// publish: JSON, persistent; returns once the broker has the message
err = bus.Publish(ctx, "catalog", "product.updated", ProductUpdated{ID: id})

// consume: runs until ctx is cancelled; return an error to retry the message
err = bus.Consume(ctx, "search.product-updated", 10, func(ctx context.Context, d amqp.Delivery) error {
	var evt ProductUpdated
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		return err
	}
	return svc.Reindex(ctx, evt.ID)
})
```

- **Retries:** a failed or panicking message waits in `<name>.retry`, is retried `MaxRetries` times, then lands in `<name>.dlq`, so nothing is lost.
- **Tracing and request ID:** both travel inside the message, so the consumer's logs and spans continue the publisher's.
- **Publishing straight to a queue:** use exchange `""` with the queue name as routing key.
- **Declare queues on both sides:** a message that matches no queue is dropped by RabbitMQ.
- **No auto-reconnect:** when the connection drops, `Consume` returns an error. Let the process exit and be restarted.

### Config (`config`)

```go
port := config.String("PORT", "8080")
workers := config.Int("WORKERS", 4)
debug := config.Bool("DEBUG", false)
timeout := config.Duration("HTTP_TIMEOUT", 5*time.Second) // "5s", "1m"
dsn := config.Must("DATABASE_URL")                        // panics at startup if unset
```

## Development

```bash
make check   # gofmt, vet and race tests in every module
make vuln    # govulncheck in every module
make tidy    # go mod tidy in every module
```

Integration tests run when these point at real services; otherwise they are skipped:

```bash
POSTGRES_TEST_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable \
RABBITMQ_TEST_URL=amqp://guest:guest@localhost:5672/ \
REDIS_TEST_ADDR=localhost:6379 \
make check
```

CI runs all of this on Go 1.26 and 1.27, with Postgres, RabbitMQ and Redis, for every pull request.

To release, run `make release V=v0.9.0`. It updates the modules to the new version, runs the checks and prints the tag commands.

## License

[MIT](LICENSE)
