package dispatch

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/notify"
)

func init() {
	hub := func() (*notify.Hub, error) {
		dp, err := setup()
		if err != nil {
			return nil, err
		}
		h, err := dp.NotifyHub()
		if err != nil {
			return nil, err
		}
		if h == nil {
			return nil, fmt.Errorf("portfolio %s has no notify block", dp.P.Name)
		}
		return h, nil
	}
	common.RegisterCommand(&cli.Command{
		Name: "notify",
		Usage: "the portfolio's notify channels (Matrix; Slack and Discord later): what the watch tells the operator that the forge " +
			"can't. The watch sends on its own; these test a channel and serve systemd's backstops",
		Commands: []*cli.Command{
			{
				Name:  "test",
				Usage: "join each channel (a Matrix room the bot was invited to), send it one message, and say which took it",
				Action: func(ctx context.Context, c *cli.Command) error {
					h, err := hub()
					if err != nil {
						return fail(err)
					}
					failed := false
					for _, ch := range h.Channels {
						if j, ok := ch.N.(notify.Joiner); ok {
							if err := j.Join(ctx); err != nil {
								fmt.Printf("FAIL  %s: joining: %v\n", ch.N.Name(), err)
								failed = true
								continue
							}
						}
						one := &notify.Hub{Portfolio: h.Portfolio, Channels: []*notify.Channel{ch}}
						err := one.Send(ctx, notify.Event{Kind: notify.KindMessage, Level: notify.Alert,
							Text: "a test from guppi notify test: this channel works"})
						if err != nil {
							fmt.Printf("FAIL  %s: %v\n", ch.N.Name(), err)
							failed = true
						} else {
							fmt.Printf("ok    %s\n", ch.N.Name())
						}
					}
					if failed {
						return common.Exit(1, "")
					}
					return nil
				},
			},
			{
				Name: "login",
				Usage: "log the Matrix bot in once: asks for its password (not echoed), keeps only the access token, " +
					"in the channel's .keys/ file, and ends the device the old token belonged to",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "channel", Usage: "the notify channel to log in for (default: the only Matrix one)"},
					&cli.StringFlag{Name: "homeserver", Usage: "before a notify block exists: the homeserver URL"},
					&cli.StringFlag{Name: "user", Value: "guppi", Usage: "the bot's user name or full Matrix ID"},
					&cli.StringFlag{Name: "token-file", Value: "matrix-guppi-token", Usage: "before a notify block exists: " +
						"the file under .keys/ to keep the token in"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					dp, err := setup()
					if err != nil {
						return fail(err)
					}
					hs, keyName, err := loginTarget(dp.P.Notify, c.String("channel"), c.String("homeserver"), c.String("token-file"))
					if err != nil {
						return common.Exit(2, err.Error())
					}
					pw, err := readPassword(fmt.Sprintf("Matrix password for %s on %s: ", c.String("user"), hs))
					if err != nil {
						return fail(err)
					}
					cl := &http.Client{Timeout: 30 * time.Second}
					l, err := notify.MatrixLogin(ctx, cl, hs, c.String("user"), pw, "guppi ("+dp.P.Name+")")
					if err != nil {
						return fail(err)
					}
					path := config.KeyPath(keyName)
					old, _ := notify.ReadKeyFile(path)
					if err := writeKey(path, l.AccessToken); err != nil {
						_ = notify.MatrixLogout(ctx, cl, hs, l.AccessToken)
						return fail(fmt.Errorf("keeping the token: %w (the new device was logged out)", err))
					}
					fmt.Printf("logged in as %s, device %s; the token is in .keys/%s\n", l.UserID, l.DeviceID, keyName)
					if old != "" && old != l.AccessToken {
						if err := notify.MatrixLogout(ctx, cl, hs, old); err != nil {
							fmt.Printf("the old token's device is still logged in (%v): end it from a client if it lingers\n", err)
						} else {
							fmt.Println("the old token's device is logged out")
						}
					}
					return nil
				},
			},
			{
				Name:      "send",
				Usage:     "send TEXT to every channel, as an alert: systemd's OnFailure unit uses it",
				ArgsUsage: "TEXT...",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "stopped", Usage: "send it as the watch stopping (loud even in quiet hours)"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					text := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
					if text == "" {
						return common.Exit(2, "give the TEXT to send")
					}
					h, err := hub()
					if err != nil {
						return fail(err)
					}
					kind := notify.KindMessage
					if c.Bool("stopped") {
						kind = notify.KindStopped
					}
					if err := h.Send(ctx, notify.Event{Kind: kind, Level: notify.Alert, Text: text}); err != nil {
						return fail(err)
					}
					return nil
				},
			},
			{
				Name: "heartbeat",
				Usage: "alert, once per silence, when the watch hasn't finished a pass within --max-age: a " +
					"systemd timer runs it, for a watch that hangs rather than exits",
				Flags: []cli.Flag{
					&cli.DurationFlag{Name: "max-age", Value: 20 * time.Minute, Usage: "how old the last pass may be"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					dp, err := setup()
					if err != nil {
						return fail(err)
					}
					out, err := dp.Heartbeat(ctx, c.Duration("max-age"))
					if err != nil {
						return fail(err)
					}
					fmt.Println(out)
					return nil
				},
			},
		},
	})
}

// loginTarget is the homeserver and .keys/ file a login is for: the portfolio's
// Matrix channel (CHANNEL, or its only one), else the flags, before a notify block
// exists.
func loginTarget(c *notify.Config, channel, homeserver, tokenFile string) (string, string, error) {
	if c != nil {
		var found []notify.ChannelConfig
		for _, ch := range c.Channels {
			if ch.Kind == notify.KindMatrix && (channel == "" || ch.Name == channel) {
				found = append(found, ch)
			}
		}
		switch {
		case len(found) == 1:
			return found[0].Homeserver, found[0].Token, nil
		case len(found) > 1:
			return "", "", errors.New("the portfolio has several Matrix channels: name one with --channel")
		case channel != "":
			return "", "", fmt.Errorf("the portfolio has no Matrix channel %q", channel)
		}
	}
	if homeserver == "" {
		return "", "", errors.New("the portfolio has no Matrix channel yet: give --homeserver")
	}
	if strings.ContainsAny(tokenFile, `/\`) || tokenFile == "" || strings.HasPrefix(tokenFile, ".") {
		return "", "", fmt.Errorf("--token-file %q: a file name under .keys/", tokenFile)
	}
	return homeserver, tokenFile, nil
}

// readPassword asks for a password on the terminal without echo, or reads one line
// from standard input when it isn't a terminal.
func readPassword(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no password on standard input")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// writeKey keeps a secret in PATH, readable only by its owner, replacing it whole.
func writeKey(path, secret string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(secret+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
