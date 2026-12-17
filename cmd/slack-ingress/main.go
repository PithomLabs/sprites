// Command slack-ingress runs the Slack interaction ingress service: it
// authenticates signed requests, maps Slack users to principals and durably
// delivers decisions, with the escalation recovery sweep running alongside.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/PithomLabs/sprites/host"
)

func main() {
	if err := run(); err != nil {
		slog.Error("slack-ingress", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := host.ServiceConfigFromEnv()
	if err != nil {
		return err
	}
	slog.Info("slack-ingress configuration", "config", cfg.String())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	engine, err := host.NewService(ctx, cfg)
	if err != nil {
		return err
	}
	defer engine.Close()

	mux := http.NewServeMux()
	mux.Handle("/slack/interactions", host.NewIngressHandler(host.IngressDeps{
		SigningSecret:   cfg.SigningSecret,
		TeamID:          cfg.TeamID,
		AllowedChannels: map[string]bool{cfg.ChannelID: true},
		Principals:      cfg.Principals,
		Revision:        engine.CurrentRevision,
		Decide:          engine.RunDecide,
	}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := engine.Ping(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	srv := &http.Server{Addr: cfg.Addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("slack-ingress listening", "addr", cfg.Addr)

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
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	engine.Close() // drains workers and closes the pool
	return nil
}
