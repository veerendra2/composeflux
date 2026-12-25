package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
)

type PruneCmd struct{}

// Run performs one Resource Prune and then exits.
func (p *PruneCmd) Run() error {
	logVersionInfo()

	ctx, stop := newSignalContext()
	defer stop()

	dClient, err := newDockerClient(ctx, dockercompose.Config{})
	if err != nil {
		return err
	}

	pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	slog.Debug("Starting one-shot resource prune")
	if err := dClient.Prune(pruneCtx); err != nil {
		slog.Error("Failed to prune Docker resources", "error", err)
		return err
	}

	slog.Info("One-shot resource prune finished")
	return nil
}
