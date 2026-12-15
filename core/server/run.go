// Package server runs a net/http server with graceful shutdown. httpx (chi, net/http) and
// ginx (gin) services use it; fiberx has its own Run.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Run serves srv until ctx is done, then shuts down gracefully (10s) and runs closers in
// order (close MQ, Redis, DB... here). Returns listen/shutdown/close errors joined.
func Run(ctx context.Context, srv *http.Server, closers ...func() error) error {
	listenErr := make(chan error, 1)
	go func() { listenErr <- srv.ListenAndServe() }()
	slog.Info("server started", "addr", srv.Addr)

	var errs []error
	select {
	case err := <-listenErr:
		errs = append(errs, err) // failed to bind, etc.
	case <-ctx.Done():
		slog.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		errs = append(errs, srv.Shutdown(sctx))
		if err := <-listenErr; !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
		}
	}
	for _, c := range closers {
		errs = append(errs, c())
	}
	return errors.Join(errs...)
}
