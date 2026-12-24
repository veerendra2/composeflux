package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
	"github.com/veerendra2/gopackages/version"
)

type PruneCmd struct{}

// Run performs one Resource Prune and then exits.
func (p *PruneCmd) Run() error {
	slog.Info("Version information", version.Info()...)
	slog.Debug("Build context", version.BuildContext()...)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dClient, err := newDockerClient(ctx, dockercompose.Config{})
	if err != nil {
		return err
	}

	pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	slog.Debug("Starting one-shot resource prune")
	if err := dClient.Prune(pruneCtx); err != nil {
		slog.Error("Resource prune failed", "error", err)
		return err
	}

	slog.Info("One-shot resource prune finished")
	return nil
}
