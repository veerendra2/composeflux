package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/veerendra2/composeflux/internal/reconcile"
)

type SyncCmd struct {
	Force        bool `name:"force" help:"Reconcile all non-suspended stacks regardless of drift" env:"SYNC_FORCE" default:"false"`
	CommonConfig `embed:""`
}

// AfterApply validates the shared configuration after CLI values are applied.
func (s *SyncCmd) AfterApply() error {
	return s.Validate()
}

// Run performs one-shot reconciliation (drift-based unless --force) and then exits.
func (s *SyncCmd) Run() error {
	rClient, ctx, cleanup, err := s.Setup()
	if err != nil {
		return err
	}
	defer cleanup()

	syncCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	slog.Debug("Starting one-shot sync", "force", s.Force)
	result, err := rClient.Sync(syncCtx, reconcile.SyncOptions{Force: s.Force})
	if err != nil {
		slog.Error("Sync failed",
			"deployed", result.Deployed,
			"deploy_failed", result.Failed,
			"load_failed", result.LoadFailed,
			"skipped", result.Skipped,
			"error", err,
		)
		return err
	}

	slog.Info("One-shot sync finished",
		"force", s.Force,
		"deployed", result.Deployed,
		"skipped", result.Skipped,
	)
	return nil
}
