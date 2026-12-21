package common

import (
	"context"
	"os"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/ekristen/guppi/pkg/config"
)

// Flags are the global flags.
func Flags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:    "log-level",
			Usage:   "Log Level",
			Aliases: []string{"l"},
			Sources: cli.EnvVars("LOG_LEVEL"),
			Value:   "info",
		},
		&cli.StringFlag{
			Name:    "log-format",
			Usage:   "the log format to use: auto, json, console",
			Sources: cli.EnvVars("LOG_FORMAT"),
			Value:   "auto",
		},
		&cli.StringFlag{
			Name:    "root",
			Usage:   "the configuration directory: personas/, skills/, roles/, portfolios/, forges/, usage.json and .keys/",
			Sources: cli.EnvVars("GUPPI_ROOT"),
			Value:   config.DefaultRoot(),
		},
		&cli.StringFlag{
			Name:    "portfolio",
			Usage:   "the portfolio to run: portfolios/<name>.yaml, its policy included",
			Sources: cli.EnvVars("GUPPI_PORTFOLIO"),
			Value:   "lab",
		},
	}
}

// Before configures logging and the paths every command reads.
func Before(ctx context.Context, c *cli.Command) (context.Context, error) {
	level, err := logrus.ParseLevel(c.String("log-level"))
	if err != nil {
		return ctx, err
	}
	logrus.SetLevel(level)
	stderrFd := int(os.Stderr.Fd()) //nolint:gosec // a file descriptor fits an int
	if c.String("log-format") == "json" || (!term.IsTerminal(stderrFd) && c.String("log-format") == "auto") {
		logrus.SetFormatter(&logrus.JSONFormatter{TimestampFormat: "2006-01-02T15:04:05Z07:00"})
	} else {
		logrus.SetFormatter(&logrus.TextFormatter{FullTimestamp: true, TimestampFormat: "15:04:05"})
	}
	// stdout carries the command's output (JSON, reports); logs go to stderr.
	logrus.SetOutput(os.Stderr)

	if err := config.SetRoot(c.String("root")); err != nil {
		return ctx, err
	}
	config.SetPortfolio(c.String("portfolio"))
	return ctx, nil
}
