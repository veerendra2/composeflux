package main

import (
	"log/slog"
	"os"

	"github.com/alecthomas/kong"
	"github.com/veerendra2/gopackages/slogger"
	"github.com/veerendra2/gopackages/version"
)

const appName = "composeflux"

type cliConfig struct {
	Run  RunCmd  `cmd:"" default:"1" help:"Run ComposeFlux in daemon mode (continuous reconciliation)"`
	Sync SyncCmd `cmd:"" help:"Perform a one-shot sync of changed or drifted stacks"`

	Log     slogger.Config   `embed:"" prefix:"log-" envprefix:"LOG_"`
	Version kong.VersionFlag `name:"version" help:"Print version information and exit"`
}

var cli cliConfig

func newParser(target any, options ...kong.Option) (*kong.Kong, error) {
	options = append([]kong.Option{
		kong.Name(appName),
		kong.Description("A GitOps continuous deployment tool for Docker Compose."),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Vars{
			"version": version.Version,
		},
	}, options...)
	return kong.New(target, options...)
}

// main parses the CLI and dispatches the selected ComposeFlux command.
func main() {
	parser, err := newParser(&cli)
	if err != nil {
		panic(err)
	}
	ctx, err := parser.Parse(os.Args[1:])
	parser.FatalIfErrorf(err)
	slog.SetDefault(slogger.New(cli.Log))

	ctx.FatalIfErrorf(ctx.Run())
}
