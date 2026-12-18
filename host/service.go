package host

// Production composition: migrations and non-destructive DDL only. It never
// truncates, seeds fixtures or drops data. The HTTP surface and shutdown
// ordering live here so they are testable without a running process.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// NewService composes the PRODUCTION ingress runtime from a validated
// configuration. It shares all execution wiring with the tested runtime but
// performs no destructive bootstrap.
func NewService(ctx context.Context, sc ServiceConfig) (*Engine, error) {
	return compose(ctx, sc.DSN, sc.BotGatewayURL, composeOptions{
		truncate:       false,
		fxApprovers:    sc.Approvers,
		staticSubjects: sc.Approvers,
		sweep:          true,
	})
}

// CurrentRevision reads the current subject revision of one approval.
func (e *Engine) CurrentRevision(ctx context.Context, approvalID string) (int64, error) {
	var rev int64
	err := e.pool.QueryRow(ctx, `SELECT subject_revision FROM approval_requests WHERE approval_id = $1`, approvalID).Scan(&rev)
	return rev, err
}

// Ping checks the database connection (readiness).
func (e *Engine) Ping(ctx context.Context) error {
	return e.pool.Ping(ctx)
}

// ServiceHandler builds the production HTTP surface: Slack interactions plus
// liveness and readiness.
func (e *Engine) ServiceHandler(sc ServiceConfig) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/slack/interactions", NewIngressHandler(IngressDeps{
		SigningSecret:   sc.SigningSecret,
		TeamID:          sc.TeamID,
		AllowedChannels: map[string]bool{sc.ChannelID: true},
		Principals:      sc.Principals,
		Revision:        e.CurrentRevision,
		Decide:          e.RunDecide,
	}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := e.Ping(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

// LogConfig logs the redacted configuration once.
func LogConfig(cfg ServiceConfig) {
	slog.Info("slack-ingress configuration", "config", cfg.String())
}

// RunService serves the ingress until ctx ends, then drains: HTTP server,
// River workers, database pool.
func RunService(ctx context.Context, sc ServiceConfig) error {
	engine, err := NewService(ctx, sc)
	if err != nil {
		return err
	}
	defer engine.Close()
	srv := &http.Server{Addr: sc.Addr, Handler: engine.ServiceHandler(sc), ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("slack-ingress listening", "addr", sc.Addr)

	select {
	case <-ctx.Done():
		slog.Info("slack-ingress shutting down on signal")
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return shutdown(shutdownCtx, srv,
		func() error { return engine.river.Stop(shutdownCtx) },
		engine.Close)
}

// shutdown drains in a fixed order: HTTP server, workers, database.
func shutdown(ctx context.Context, srv interface{ Shutdown(context.Context) error }, drain func() error, closeDB func()) error {
	if err := srv.Shutdown(ctx); err != nil {
		return err
	}
	if err := drain(); err != nil {
		return err
	}
	closeDB()
	return nil
}
