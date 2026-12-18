// Command slack-ingress runs the Slack interaction ingress service: it
// authenticates signed requests, maps Slack users to principals and durably
// delivers decisions, with the escalation recovery sweep running alongside.
package main

import (
	"context"
	"flag"
	"fmt"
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
	check := flag.Bool("check", false, "validate configuration, protected files and the database, then exit")
	flag.Parse()
	cfg, err := host.ServiceConfigFromEnv()
	if err != nil {
		return err
	}
	host.LogConfig(cfg)
	if *check {
		engine, err := host.NewService(context.Background(), cfg)
		if err != nil {
			return err
		}
		engine.Close()
		fmt.Println("slack-ingress: check ok (configuration, protected files, PostgreSQL 18, migrations)")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return host.RunService(ctx, cfg)
}
