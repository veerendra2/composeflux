package main

import (
	"context"
	"log/slog"
	"time"
)

type ApplyCmd struct {
	CommonConfig `embed:""`
	Force        bool `name:"force" help:"Force Sync: redeploy every non-suspended stack regardless of Change Impact"`
}

// AfterApply validates the shared configuration after CLI values are applied.
func (a *ApplyCmd) AfterApply() error {
	return a.Validate()
}

// Run performs one Git Sync and then exits.
func (a *ApplyCmd) Run() error {
	rClient, ctx, cleanup, err := a.Setup()
	if err != nil {
		return err
	}
	defer cleanup()

	applyCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	slog.Debug("Starting one-shot apply")
	if err := rClient.GitSync(applyCtx, a.Force); err != nil {
		slog.Error("Failed to apply Git Sync", "error", err)
		return err
	}

	slog.Info("One-shot apply finished")
	return nil
}
