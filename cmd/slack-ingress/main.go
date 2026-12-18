// Command slack-ingress runs the Slack interaction ingress service: it
// authenticates signed requests, maps Slack users to principals and durably
// delivers decisions, with the escalation recovery sweep running alongside.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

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
	host.LogConfig(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return host.RunService(ctx, cfg)
}
