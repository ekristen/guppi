package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"

	_ "github.com/ekristen/guppi/pkg/commands/dispatch"
	_ "github.com/ekristen/guppi/pkg/commands/personas"
	_ "github.com/ekristen/guppi/pkg/commands/setup"
	_ "github.com/ekristen/guppi/pkg/commands/tui"
	_ "github.com/ekristen/guppi/pkg/commands/usage"
)

func main() {
	var exitCode int

	func() {
		defer func() {
			if r := recover(); r != nil {
				logrus.WithField("panic", r).Error("panic recovered")
				exitCode = 1
			}
		}()

		app := &cli.Command{
			Name:    common.AppVersion.Name,
			Usage:   "the deterministic dispatcher for the persona pipeline",
			Version: common.AppVersion.Summary,
			Authors: []any{
				"Erik Kristensen <erik@erikkristensen.com>",
			},
			Commands: common.GetCommands(),
			CommandNotFound: func(ctx context.Context, command *cli.Command, s string) {
				logrus.WithField("command", s).Error("command not found")
			},
			EnableShellCompletion: true,
			Before:                common.Before,
			Flags:                 common.Flags(),
			ExitErrHandler: func(_ context.Context, _ *cli.Command, err error) {
				// Exit codes are part of the contract (2: Khan is needed, 3: the usage
				// gate refused), so main sets them, not urfave's handler.
				_ = err
			},
		}

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := app.Run(ctx, os.Args); err != nil {
			if code, ok := common.ExitCodeOf(err); ok {
				if msg := err.Error(); msg != "" {
					logrus.Error(msg)
				}
				exitCode = code
				return
			}
			logrus.WithError(err).Error("fatal error")
			exitCode = 1
		}
	}()

	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
