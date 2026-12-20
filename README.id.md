# nauron

[English](README.md) | **Bahasa Indonesia**

[![CI](https://github.com/naufalatha/nauron/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/naufalatha/nauron/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/naufalatha/nauron.svg)](https://pkg.go.dev/github.com/naufalatha/nauron)

Toolkit Go untuk microservice backend. nauron memberi setiap service fondasi yang sama: setup HTTP, satu format respons JSON, logging, tracing, config, serta client siap pakai untuk Postgres, Redis, Elasticsearch dan RabbitMQ.

nauron adalah toolkit, bukan framework. Pakai hanya modul yang kamu butuhkan, dan struktur project tetap milikmu.

Untuk memulai service baru dengan cepat, pakai [nauron-go-template](https://github.com/naufalatha/nauron-go-template): API dan worker siap jalan yang dibangun di atas nauron.

## Fitur

- **HTTP untuk Fiber dan chi/net/http.** Keduanya berperilaku sama:
  - Setiap request mendapat request ID, span trace dan satu baris access log.
  - Panic ditangkap dan tidak mematikan server.
  - Probe `/health` dan `/ready` tersedia.
- **Satu format respons JSON** untuk sukses maupun error. Error internal tidak pernah dikirim ke client.
- **Validasi request** lewat tag struct `validate`. Respons 400 menyebutkan field mana saja yang gagal.
- **Request context.** Request ID, user ID dan bahasa dibaca sekali dari header, lalu diambil dari `ctx`.
- **Log JSON** yang otomatis membawa `request_id` dan `trace_id`.
- **Tracing OpenTelemetry** untuk HTTP, SQL, Redis, Elasticsearch, RabbitMQ dan panggilan HTTP keluar. Satu trace mengikuti request melewati semua service.
- **Client Postgres** (GORM), **Redis**, **Elasticsearch** dan **RabbitMQ** yang dicek saat startup. RabbitMQ sudah dilengkapi retry dan dead-letter queue.
- **Tidak ada data sensitif di telemetri.** Nilai query tidak pernah masuk ke log maupun trace.
- **Graceful shutdown** dan config dari environment variable.

## Modul

Setiap modul punya `go.mod` sendiri, jadi kamu hanya mengunduh yang dipakai. **Gunakan versi yang sama untuk semua modul nauron.**

| Modul | Import path | Kegunaan |
|---|---|---|
| core | `github.com/naufalatha/nauron` | `core/config`, `core/logger`, `core/response`, `core/validate`, `core/requestctx`, `core/health`, `core/httpclient`, `core/tracer/otel`, `core/server` |
| fiberx | `.../nauron/http/fiberx` | Server Fiber v3 dengan middleware, penulis respons dan graceful shutdown |
| httpx | `.../nauron/http/httpx` | Middleware dan penulis respons untuk chi dan net/http |
| gormx | `.../nauron/database/gormx` | Postgres lewat GORM |
| redisx | `.../nauron/database/redisx` | Redis (go-redis v9) |
| elasticx | `.../nauron/database/elasticx` | Typed client Elasticsearch v8 |
| rabbitx | `.../nauron/messaging/rabbitx` | Publish dan consume RabbitMQ, dengan retry dan DLQ |

## Instalasi

Membutuhkan Go 1.26 atau lebih baru.

```bash
go get github.com/naufalatha/nauron@latest github.com/naufalatha/nauron/http/fiberx@latest
```

Tambahkan modul lain dengan cara yang sama, misalnya `.../database/gormx@latest`.

**Upgrade dari v0.7:**
- fiberx sekarang memakai Fiber v3. Handler menerima `fiber.Ctx`, bukan `*fiber.Ctx`, dan `c.UserContext()` menjadi `c.Context()`.
- `fiberx.Bind` hanya menerima JSON.
- `core/tracer` dihapus: pakai `otel.WithEndpoint` dan opsi lain dari `core/tracer/otel`.
- ginx dihapus; service yang memakai gin tetap di v0.7.x.

## Mulai cepat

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

## Cara pakai

### Respons dan error (`response`)

Setiap endpoint menjawab dengan format JSON yang sama:

```json
{ "success": true,  "code": "OK",        "message": "success",        "data": {}, "meta": {"page": 1, "per_page": 20, "total": 95}, "request_id": "..." }
{ "success": false, "code": "NOT_FOUND", "message": "user not found", "request_id": "..." }
```

Kembalikan `*response.Error`, dan adapter yang menulis respons error-nya:

```go
return response.NotFound("user not found") // juga BadRequest, Unauthorized, Forbidden, Conflict

// error bisnis milikmu sendiri
var ErrBalance = response.NewError(422, "INSUFFICIENT_BALANCE", "balance too low")
return ErrBalance.Wrap(err) // penyebabnya dicatat di log, tidak pernah dikirim ke client
```

Error lain menjadi 500 `"internal server error"`. Error aslinya dicatat di log dan di trace.

Penulis respons per adapter:

| | Fiber (`fiberx`) | chi, net/http (`httpx`) |
|---|---|---|
| 200 | `fiberx.OK(c, data)` | `httpx.OK(w, r, data)` |
| 201 | `fiberx.Created(c, data)` | `httpx.Created(w, r, data)` |
| 200 + paging | `fiberx.List(c, data, meta)` | `httpx.List(w, r, data, meta)` |
| error | `return err` | `httpx.Fail(w, r, err)` |
| baca body | `fiberx.Bind(c, &req)` | `httpx.Bind(r, &req)` |

### Validasi (`validate`)

`Bind` membaca body JSON dan memeriksa tag `validate` ([go-playground/validator](https://github.com/go-playground/validator)):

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

Validasi yang gagal menjadi 400 yang menyebutkan field-nya, supaya client bisa menandainya di form:

```json
{ "success": false, "code": "BAD_REQUEST", "message": "email: email; name: max=100", "request_id": "...",
  "errors": [{"field": "email", "rule": "email"}, {"field": "name", "rule": "max", "param": "100"}] }
```

Body yang kosong atau rusak menjadi 400 `"invalid request body"`, dan body di atas 4 MB menjadi 413. Untuk parameter path atau query, isi struct-nya sendiri lalu panggil `validate.Struct(&req)`.

### HTTP dengan Fiber (`fiberx`)

```go
srv := fiberx.New(fiberx.WithName("user-service"), fiberx.WithLogger(log))

v1 := srv.Group("/api/v1")
v1.Handle(fiber.MethodGet, "/users/:id", h.Get)

me := v1.Group("/me", middleware.AuthUser()) // route yang butuh user login
me.Handle(fiber.MethodGet, "", h.Me)

return srv.Run(ctx, ":8080", bus.Close, rdb.Close) // saat shutdown: selesaikan request, lalu tutup ini berurutan
```

Middleware adalah fungsi bertipe `func(next fiber.Handler) fiber.Handler`. Pasang secara global (`fiberx.WithGlobalDecorator`), per group (`Group(prefix, mw...)`) atau per route (`Handle(method, path, h, mw...)`). Di test, panggil `srv.App().Test(req)`.

### HTTP dengan chi atau net/http (`httpx`)

```go
r := chi.NewRouter()
r.Use(httpx.Middleware(log, httpx.WithRoute(func(r *http.Request) string {
	return chi.RouteContext(r.Context()).RoutePattern() // nama trace mengikuti route
})))
r.NotFound(httpx.NotFound)
r.MethodNotAllowed(httpx.MethodNotAllowed)
r.Get("/api/v1/users/{id}", h.Get)
r.With(httpx.AuthUser()).Get("/api/v1/me", h.Me)

srv := &http.Server{Addr: ":8080", Handler: r, ReadHeaderTimeout: 10 * time.Second}
return server.Run(ctx, srv, bus.Close, rdb.Close) // core/server: graceful shutdown
```

Dengan `http.ServeMux`, `WithRoute` tidak diperlukan. Daftarkan `mux.HandleFunc("/", httpx.NotFound)` untuk 404.

### Health dan readiness (`health`)

- `/health` selalu tersedia dan hanya menyatakan proses sedang berjalan.
- `/ready` juga memeriksa dependency, dan langsung gagal begitu shutdown dimulai, supaya load balancer berhenti mengirim traffic lebih dulu.

```go
probe := health.New(ctx, map[string]health.Check{ // ctx: yang dibatalkan saat SIGTERM
	"postgres": sqlDB.PingContext,                 // sqlDB, _ := db.DB()
	"redis":    func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
})
srv := fiberx.New(fiberx.WithReadiness(probe)) // chi: httpx.Middleware(log, httpx.WithReadiness(probe))
```

Worker tanpa server HTTP menyajikan probe di port sendiri: `go http.ListenAndServe(":8081", probe)`.

Di Kubernetes, arahkan liveness probe ke `/health` dan readiness probe ke `/ready`, lalu tambahkan `preStop` sleep singkat (`sleep 5`) supaya traffic berhenti sebelum server berhenti.

### Request context (`requestctx`)

Middleware membaca `X-Request-ID`, `X-User-ID` dan `Accept-Language` sekali. Code kamu membacanya dari `ctx`:

```go
v := requestctx.From(ctx) // v.RequestID, v.UserID, v.Language
```

Di worker dan test, isi sendiri: `ctx = requestctx.With(ctx, requestctx.Values{UserID: "u1"})`.

> **Keamanan:** `X-User-ID` dipercaya apa adanya. API gateway kamu wajib mengautentikasi user dan menghapus header ini dari request client. `AuthUser()` menjawab 401 jika header ini tidak ada.

### Logging (`logger`)

```go
log := logger.New("user-service", config.String("LOG_LEVEL", "info")) // juga menjadi default slog
log.InfoContext(ctx, "user created", "id", u.ID)
// {"level":"INFO","msg":"user created","service":"user-service","id":"42","request_id":"...","trace_id":"...","span_id":"..."}
```

Pakai method `*Context` (`InfoContext`, `ErrorContext`, …) supaya setiap baris log membawa request ID dan trace ID.

**Grafana Loki:** log ditulis ke stdout, jadi service tidak perlu diubah. Biarkan agent seperti Grafana Alloy mengumpulkan log container. Pakai hanya `service` dan `level` sebagai label Loki, dan cari satu request lewat query: `{service="user-service"} | json | request_id="..."`.

### Tracing (`tracer/otel`, `httpclient`)

Aktifkan tracing sekali saat startup. Setelah itu request HTTP, query, perintah Redis, request Elasticsearch dan pesan RabbitMQ otomatis mendapat span:

```go
_, shutdown, err := otel.NewTracer(ctx,
	otel.WithServiceName("user-service"),
	otel.WithEndpoint(config.String("OTEL_ENDPOINT", "")), // mis. "otel-collector:4318"; kosong = mati
	otel.WithInsecure(true),                               // HTTP biasa ke collector
)
if err != nil {
	return err
}
defer shutdown(context.Background()) // mengirim span yang tersisa
```

Bisa dipakai dengan backend OTLP apa pun: Grafana Tempo, Jaeger, Elastic APM, dan lainnya. Untuk backend hosted yang butuh header auth, isi `OTEL_EXPORTER_OTLP_HEADERS`.

Untuk menambah span sendiri:

```go
ctx, span := otel.Tracer("user-service").Start(ctx, "UserService.Create") // go.opentelemetry.io/otel
defer span.End()
```

Untuk memanggil service lain lewat HTTP, pakai `httpclient.Transport`. Panggilan itu mendapat span sendiri, dan service tujuan melanjutkan trace dan request ID yang sama:

```go
client := &http.Client{Transport: httpclient.Transport(nil), Timeout: 10 * time.Second}
req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://order-service/api/v1/orders", nil)
res, err := client.Do(req)
```

**Metrics:** nauron tidak mengirim metrics sendiri. Aktifkan [spanmetrics connector](https://github.com/open-telemetry/opentelemetry-collector-contrib/tree/main/connector/spanmetricsconnector) di OpenTelemetry Collector atau Grafana Alloy. Connector itu mengubah span menjadi metrics jumlah request, error dan latensi untuk Prometheus.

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

Hasilnya `*gorm.DB` biasa. Setiap query mendapat span. Query yang gagal dan query yang lebih lambat dari 200ms (ubah dengan `WithSlowThreshold`) dicatat di log. Nilai query tidak pernah masuk ke log maupun trace.

### Redis (`redisx`)

```go
rdb, err := redisx.New(ctx, redisx.WithAddress(config.Must("REDIS_ADDR")), redisx.WithPassword(config.String("REDIS_PASSWORD", "")))

name, err := rdb.Get(ctx, key).Result()
if errors.Is(err, redisx.Nil) {
	// key tidak ada
}
```

Hasilnya `*redis.Client` biasa. Setiap perintah mendapat span, tanpa argumennya.

### Elasticsearch (`elasticx`)

```go
es, err := elasticx.New(ctx, elasticx.WithAddresses("http://localhost:9200"), elasticx.WithBasicAuth(user, pass))

res, err := es.Search().Index("products").Q("name:shoe").Do(ctx)
```

Hasilnya typed client v8. Setiap request mendapat span, tanpa body pencariannya.

### RabbitMQ (`rabbitx`)

```go
bus, err := rabbitx.New(
	rabbitx.WithURL(config.Must("RABBITMQ_URL")),
	rabbitx.WithQueues(rabbitx.Queue{
		Name:       "search.product-updated",
		Exchange:   "catalog",         // topic exchange, opsional
		RoutingKey: "product.updated", // default: Name
		MaxRetries: 3,                 // setelah itu pesan pindah ke <name>.dlq
		RetryDelay: 10 * time.Second,
	}),
)
if err != nil {
	return err
}
defer bus.Close()

// publish: JSON, persistent; kembali setelah broker menerima pesannya
err = bus.Publish(ctx, "catalog", "product.updated", ProductUpdated{ID: id})

// consume: berjalan sampai ctx dibatalkan; kembalikan error untuk mengulang pesan
err = bus.Consume(ctx, "search.product-updated", 10, func(ctx context.Context, d amqp.Delivery) error {
	var evt ProductUpdated
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		return err
	}
	return svc.Reindex(ctx, evt.ID)
})
```

- **Retry:** pesan yang gagal atau panic menunggu di `<name>.retry`, diulang `MaxRetries` kali, lalu masuk ke `<name>.dlq`, jadi tidak ada yang hilang.
- **Tracing dan request ID:** keduanya ikut di dalam pesan, jadi log dan span consumer melanjutkan milik publisher.
- **Publish langsung ke queue:** pakai exchange `""` dengan nama queue sebagai routing key.
- **Declare queue di kedua sisi:** pesan yang tidak cocok dengan queue mana pun dibuang oleh RabbitMQ.
- **Tidak ada auto-reconnect:** saat koneksi putus, `Consume` mengembalikan error. Biarkan proses keluar dan di-restart.

### Config (`config`)

```go
port := config.String("PORT", "8080")
workers := config.Int("WORKERS", 4)
debug := config.Bool("DEBUG", false)
timeout := config.Duration("HTTP_TIMEOUT", 5*time.Second) // "5s", "1m"
dsn := config.Must("DATABASE_URL")                        // panic saat startup jika kosong
```

## Lisensi

[MIT](LICENSE)
