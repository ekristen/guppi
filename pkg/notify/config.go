package notify

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// Channel kinds.
const (
	KindMatrix  = "matrix"
	KindSlack   = "slack"   // recognized, not built
	KindDiscord = "discord" // recognized, not built
)

// Config is a portfolio's `notify:` block.
//
//	notify:
//	  quiet_hours: "22:00-07:00"   # alerts become notices, except the loop stopping
//	  timezone: America/Denver     # for quiet_hours; the machine's when empty
//	  channels:
//	    - name: room
//	      kind: matrix
//	      homeserver: https://matrix.example
//	      room: "!abc123:example"
//	      token: matrix-guppi-token    # .keys/<token>: the bot's access token
type Config struct {
	QuietHours string          `yaml:"quiet_hours,omitempty"`
	Timezone   string          `yaml:"timezone,omitempty"`
	Channels   []ChannelConfig `yaml:"channels"`
}

// ChannelConfig is one channel. Which fields count depends on Kind.
type ChannelConfig struct {
	Name   string `yaml:"name"`
	Kind   string `yaml:"kind"`
	Detail string `yaml:"detail,omitempty"` // full (default) or minimal
	Token  string `yaml:"token,omitempty"`  // a file under .keys/: never the secret itself

	Homeserver string `yaml:"homeserver,omitempty"` // matrix
	Room       string `yaml:"room,omitempty"`       // matrix: a room ID

	Webhook string `yaml:"webhook,omitempty"` // slack, discord: a file under .keys/ holding the webhook URL
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	roomRe = regexp.MustCompile(`^![^:\s]+:\S+$`)
	keyRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// Check is what is wrong with C, as config check reports it. KEY says whether a
// .keys/ file exists.
func (c *Config) Check(key func(name string) bool) []string {
	if c == nil {
		return nil
	}
	var bad []string
	f := func(format string, a ...any) { bad = append(bad, fmt.Sprintf("notify: "+format, a...)) }
	if c.Timezone != "" {
		if _, err := time.LoadLocation(c.Timezone); err != nil {
			f("timezone %q: %v", c.Timezone, err)
		}
	}
	if _, err := ParseQuiet(c.QuietHours, time.UTC); err != nil {
		f("%v", err)
	}
	if len(c.Channels) == 0 {
		f("no channels")
	}
	seen := map[string]bool{}
	for i, ch := range c.Channels {
		at := fmt.Sprintf("channel %d (%s)", i, ch.Name)
		if !nameRe.MatchString(ch.Name) {
			f("%s: name must be lowercase letters, digits and dashes", at)
		}
		if seen[ch.Name] {
			f("%s: a second channel of that name", at)
		}
		seen[ch.Name] = true
		if ch.Detail != "" && ch.Detail != "full" && ch.Detail != "minimal" {
			f("%s: detail is full or minimal", at)
		}
		needKey := func(field, name string, required bool) {
			switch {
			case name == "" && required:
				f("%s: %s names no file under .keys/", at, field)
			case name == "":
			case !keyRe.MatchString(name):
				f("%s: %s %q is a file name under .keys/, not a secret or a path", at, field, name)
			case key != nil && !key(name):
				f("%s: %s .keys/%s is missing", at, field, name)
			}
		}
		switch ch.Kind {
		case KindMatrix:
			if !httpURL(ch.Homeserver) {
				f("%s: homeserver must be an http(s) URL", at)
			}
			if !roomRe.MatchString(ch.Room) {
				f("%s: room must be a room ID (!id:server), not an alias", at)
			}
			needKey("token", ch.Token, true)
		case KindSlack, KindDiscord:
			f("%s: %s is not built yet (matrix is)", at, ch.Kind)
		default:
			f("%s: kind %q is not one of matrix, slack, discord", at, ch.Kind)
		}
	}
	return bad
}

func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// Build is the hub C describes for PORTFOLIO, its tokens read through READKEY, its
// sent state kept in DIR. A configuration that Check refuses is refused here too.
func Build(c *Config, portfolio, dir string, readKey func(name string) (string, error)) (*Hub, error) {
	if c == nil {
		return nil, nil
	}
	if bad := c.Check(nil); len(bad) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(bad, "; "))
	}
	var loc *time.Location
	if c.Timezone != "" {
		loc, _ = time.LoadLocation(c.Timezone)
	}
	q, _ := ParseQuiet(c.QuietHours, loc)
	h := &Hub{Portfolio: portfolio, Quiet: q, Dir: dir}
	cl := &http.Client{Timeout: 15 * time.Second}
	for _, ch := range c.Channels {
		tok := ""
		if ch.Token != "" {
			t, err := readKey(ch.Token)
			if err != nil {
				return nil, fmt.Errorf("notify channel %s: %w", ch.Name, err)
			}
			tok = t
		}
		var n Notifier
		switch ch.Kind {
		case KindMatrix:
			n = &Matrix{ChannelName: ch.Name, Homeserver: ch.Homeserver, Room: ch.Room, Token: tok, HTTP: cl}
		default:
			n = &Webhook{ChannelName: ch.Name, Kind: ch.Kind}
		}
		h.Channels = append(h.Channels, &Channel{N: n, Minimal: ch.Detail == "minimal"})
	}
	return h, nil
}

// ReadKeyFile reads one token file, trimmed.
func ReadKeyFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	return t, nil
}
