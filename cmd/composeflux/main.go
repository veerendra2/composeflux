package main

import (
	"log/slog"

	"github.com/alecthomas/kong"
	"github.com/veerendra2/gopackages/slogger"
	"github.com/veerendra2/gopackages/version"
)

const appName = "composeflux"

var cli struct {
	Run   RunCmd   `cmd:"" default:"1" help:"Run ComposeFlux in daemon mode (continuous reconciliation)"`
	Apply ApplyCmd `cmd:"" help:"Perform one Git Sync and deploy changed stacks, then exit"`
	Prune PruneCmd `cmd:"" help:"Perform one Resource Prune and exit"`

	Log     slogger.Config   `embed:"" prefix:"log-" envprefix:"LOG_"`
	Version kong.VersionFlag `name:"version" help:"Print version information and exit"`
}

// main parses the CLI and dispatches the selected ComposeFlux command.
func main() {
	ctx := kong.Parse(&cli,
		kong.Name(appName),
		kong.Description("A GitOps continuous deployment tool for Docker Compose."),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Vars{
			"version": version.Version,
		},
	)
	slog.SetDefault(slogger.New(cli.Log))

	ctx.FatalIfErrorf(ctx.Run())
}
