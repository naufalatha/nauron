// Package health answers the orchestrator's probes. /health (liveness) only says the process
// runs; /ready (readiness) also checks the service's dependencies and fails as soon as
// shutdown starts, so the load balancer stops sending traffic before the server closes.
//
//	probe := health.New(ctx, map[string]health.Check{ // ctx: cancelled on SIGTERM
//	    "postgres": sqlDB.PingContext,
//	    "redis":    func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
//	})
//	srv := fiberx.New(fiberx.WithReadiness(probe)) // or httpx.WithReadiness(probe)
//
// A worker with no HTTP server serves the probe on its own port:
//
//	go http.ListenAndServe(":8081", probe) // GET /health and GET /ready
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/naufalatha/nauron/core/response"
)

// Paths the probes are served on. Adapters neither trace nor access-log them.
const (
	LivePath  = "/health"
	ReadyPath = "/ready"
)

// Check reports whether one dependency is usable, e.g. sqlDB.PingContext.
type Check func(ctx context.Context) error

// Timeout bounds one readiness answer, all checks together.
const Timeout = 2 * time.Second

// Probe runs the readiness checks.
type Probe struct {
	life   context.Context
	checks map[string]Check
}

// New returns a probe whose readiness fails once life is done (pass the context cancelled
// on SIGTERM) or while any check fails.
func New(life context.Context, checks map[string]Check) *Probe {
	return &Probe{life: life, checks: checks}
}

// Ready runs the checks and returns the HTTP status and envelope to answer with: 200, or 503
// with code NOT_READY. Data maps each check to "ok" or "down"; a failure's cause is logged,
// not sent.
func (p *Probe) Ready(ctx context.Context) (int, response.Body) {
	if p.life.Err() != nil {
		return http.StatusServiceUnavailable, response.Body{Code: "NOT_READY", Message: "shutting down"}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	ok := true
	data := make(map[string]string, len(p.checks))
	for name, check := range p.checks {
		data[name] = "ok"
		if err := check(ctx); err != nil {
			ok = false
			data[name] = "down"
			slog.WarnContext(ctx, "readiness check failed", "check", name, "err", err)
		}
	}
	if !ok {
		return http.StatusServiceUnavailable, response.Body{Code: "NOT_READY", Message: "not ready", Data: data}
	}
	return http.StatusOK, response.Body{Success: true, Code: "OK", Message: "success", Data: data}
}

// ServeHTTP answers GET /health with 200 and any other path with Ready, for a probe port.
func (p *Probe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := http.StatusOK, response.Body{Success: true, Code: "OK", Message: "success", Data: map[string]string{"status": "ok"}}
	if r.URL.Path != LivePath {
		status, body = p.Ready(r.Context())
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
