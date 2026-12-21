// Package discobox drives the discobox CLI: listing persona boxes by tag, their
// agents' states, archiving, and the proxy's audit trail of Anthropic requests.
// It shells out to the CLI.
package discobox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Idle are agent states that spend nothing.
var Idle = map[string]bool{"done": true, "blocked": true, "idle": true, "exited": true, "finished": true}

// Live are box display states in which the box may still be working.
var Live = map[string]bool{"running": true, "starting": true, "creating": true}

// ProgramStatus is what an agent session last reported.
type ProgramStatus struct {
	App        string    `json:"app"`
	State      string    `json:"state"`
	ReportedAt LooseTime `json:"reportedAt"`
}

// Box is one discobox, as `discobox ls -o json` lists it.
type Box struct {
	ID          string
	CreatedAt   time.Time
	DisplayName string
	Tags        map[string]string
	State       string // runtime.displayState
	Sessions    []ProgramStatus
}

// Agent is the first session's status: what the primary agent last said.
func (b *Box) Agent() ProgramStatus {
	if len(b.Sessions) == 0 {
		return ProgramStatus{}
	}
	return b.Sessions[0]
}

// Working is a live box whose agent is not idle: no session, or any not idle.
func (b *Box) Working() bool {
	if !Live[b.State] {
		return false
	}
	if len(b.Sessions) == 0 {
		return true
	}
	for _, s := range b.Sessions {
		if !Idle[s.State] {
			return true
		}
	}
	return false
}

type rawBox struct {
	ID          string    `json:"id"`
	CreatedAt   LooseTime `json:"createdAt"`
	DisplayName string    `json:"displayName"`
	Meta        struct {
		Tags LooseTags `json:"tags"`
	} `json:"meta"`
	Runtime struct {
		DisplayState string `json:"displayState"`
		AgentStatus  struct {
			Sessions []struct {
				ProgramStatus ProgramStatus `json:"programStatus"`
			} `json:"sessions"`
		} `json:"agentStatus"`
	} `json:"runtime"`
}

// Runner runs the discobox CLI. Tests replace it.
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout []byte, err error)
}

// Exec runs the real binary.
type Exec struct{ Bin string }

// Run runs discobox with args.
func (e Exec) Run(ctx context.Context, args ...string) ([]byte, error) {
	return e.RunIn(ctx, "", nil, args...)
}

// DirRunner runs the discobox CLI in a directory with environment added: `run`
// resolves --bind policy paths from its working directory. A Runner that isn't
// one (a test's) gets the args alone.
type DirRunner interface {
	RunIn(ctx context.Context, dir string, env []string, args ...string) ([]byte, error)
}

// RunIn runs discobox with args in dir (the current one when empty), with env
// added to this process's.
func (e Exec) RunIn(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	bin := e.Bin
	if bin == "" {
		bin = "discobox"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return out.Bytes(), fmt.Errorf("discobox %s: %s", strings.Join(args, " "), msg)
	}
	return out.Bytes(), nil
}

// StdinRunner runs the discobox CLI with STDIN on its standard input: how a
// secret value reaches it without showing in a process list.
type StdinRunner interface {
	RunStdin(ctx context.Context, stdin []byte, args ...string) ([]byte, error)
}

// RunStdin runs discobox with args, STDIN on its standard input.
func (e Exec) RunStdin(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	bin := e.Bin
	if bin == "" {
		bin = "discobox"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return out.Bytes(), fmt.Errorf("discobox %s: %s", strings.Join(args, " "), msg)
	}
	return out.Bytes(), nil
}

// SetToken writes TOKEN, good until EXPIRES, as token secret NAME's value. The
// value goes on standard input, never on the command line.
func (c *Client) SetToken(ctx context.Context, name, token string, expires time.Time) error {
	sr, ok := c.R.(StdinRunner)
	if !ok {
		return fmt.Errorf("this discobox runner can't write a secret value")
	}
	v := map[string]any{"token": token}
	if !expires.IsZero() {
		v["accessTokenExpiresAt"] = expires.UnixMilli()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = sr.RunStdin(ctx, b, "secret", "update", name, "--value-json", "@/dev/stdin")
	return err
}

// Secret is one of the project's secrets as `secret ls` lists it: never a value.
type Secret struct {
	Name           string        `json:"name"`
	Type           string        `json:"type"`
	RefreshCommand []string      `json:"refreshCommand"`
	TTLSeconds     int           `json:"ttlSeconds"`
	Routes         []SecretRoute `json:"routes"`
}

// SecretRoute is one of a secret's routes.
type SecretRoute struct {
	Methods []string `json:"methods"`
	Hosts   []string `json:"hosts"`
	Paths   []string `json:"paths"`
	Blocked bool     `json:"blocked"`
	GraphQL any      `json:"graphql"`
	MCP     any      `json:"mcp"`
	Body    any      `json:"body"`
	WS      any      `json:"ws"`
}

// String is the route as `secret create --route` takes it: [METHODS ]HOSTS[PATHS][=blocked].
// A route with graphql=, mcp=, body= or ws= is marked, not spelled out: guppi
// writes none, so it only needs to tell one apart.
func (r SecretRoute) String() string {
	s := strings.Join(r.Hosts, ",") + strings.Join(r.Paths, ",")
	if len(r.Methods) > 0 {
		s = strings.Join(r.Methods, ",") + " " + s
	}
	if r.GraphQL != nil || r.MCP != nil || r.Body != nil || r.WS != nil {
		s += " (+options)"
	}
	if r.Blocked {
		s += "=blocked"
	}
	return s
}

// Secrets is the project's secrets: names, types, routes, refresh commands.
func (c *Client) Secrets(ctx context.Context) ([]Secret, error) {
	out, err := c.R.Run(ctx, "secret", "ls", "-o", "json")
	if err != nil {
		return nil, err
	}
	var l struct {
		Secrets []Secret `json:"secrets"`
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("discobox secret ls: %w", err)
	}
	return l.Secrets, nil
}

// SecretNames is the names of the project's secrets (no values: the list has none).
func (c *Client) SecretNames(ctx context.Context) ([]string, error) {
	l, err := c.Secrets(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(l))
	for _, s := range l {
		names = append(names, s.Name)
	}
	return names, nil
}

// RefreshSecret is a token secret whose value a command on this machine prints:
// discobox runs it once on create, and again whenever the value goes stale.
type RefreshSecret struct {
	Name    string
	Routes  []string // as --route takes them
	Refresh string   // the command line, run without a shell
	TTL     string   // e.g. 50m
}

func (s RefreshSecret) flags() []string {
	var a []string
	for _, r := range s.Routes {
		a = append(a, "--route", r)
	}
	return append(a, "--refresh-command", s.Refresh, "--ttl", s.TTL)
}

// CreateRefreshSecret creates S. Its first value comes from its refresh
// command, so no value passes through guppi's arguments.
func (c *Client) CreateRefreshSecret(ctx context.Context, s RefreshSecret) error {
	_, err := c.R.Run(ctx, append([]string{"secret", "create", "--name", s.Name, "--type", "token"}, s.flags()...)...)
	return err
}

// UpdateRefreshSecret sets S's routes (replacing them), refresh command and TTL.
// Its value is left as it is.
func (c *Client) UpdateRefreshSecret(ctx context.Context, s RefreshSecret) error {
	_, err := c.R.Run(ctx, append([]string{"secret", "update", s.Name}, s.flags()...)...)
	return err
}

// RunIn runs args in dir with env when the runner can, else args alone.
func (c *Client) RunIn(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	if dr, ok := c.R.(DirRunner); ok {
		return dr.RunIn(ctx, dir, env, args...)
	}
	return c.R.Run(ctx, args...)
}

// Client is the discobox CLI.
type Client struct{ R Runner }

// New returns a client for the discobox on PATH.
func New() *Client { return &Client{R: Exec{}} }

// List lists boxes carrying every tag (KEY or KEY=VALUE); archived includes
// archived ones.
func (c *Client) List(ctx context.Context, archived bool, tags ...string) ([]Box, error) {
	args := []string{"ls", "-o", "json"}
	if archived {
		args = append(args, "--archived")
	}
	for _, t := range tags {
		args = append(args, "--tag", t)
	}
	out, err := c.R.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Sandboxes []rawBox `json:"sandboxes"`
	}
	if len(bytes.TrimSpace(out)) > 0 {
		if err := json.Unmarshal(out, &doc); err != nil {
			return nil, fmt.Errorf("discobox ls: %w", err)
		}
	}
	boxes := make([]Box, 0, len(doc.Sandboxes))
	for _, r := range doc.Sandboxes {
		b := Box{ID: r.ID, CreatedAt: r.CreatedAt.Time, DisplayName: r.DisplayName, Tags: r.Meta.Tags,
			State: r.Runtime.DisplayState}
		if b.Tags == nil {
			b.Tags = map[string]string{}
		}
		if b.State == "" {
			b.State = "?"
		}
		for _, s := range r.Runtime.AgentStatus.Sessions {
			b.Sessions = append(b.Sessions, s.ProgramStatus)
		}
		boxes = append(boxes, b)
	}
	return boxes, nil
}

// AgentState is (box display state, agent state, when the agent reported it);
// "gone" when discobox no longer lists the box.
func (c *Client) AgentState(ctx context.Context, id string) (string, string, time.Time, error) {
	boxes, err := c.List(ctx, false)
	if err != nil {
		return "", "", time.Time{}, err
	}
	for i := range boxes {
		if boxes[i].ID == id {
			a := boxes[i].Agent()
			return boxes[i].State, a.State, a.ReportedAt.UTC(), nil
		}
	}
	return "gone", "", time.Time{}, nil
}

// Archive archives a box (`discobox rm`).
func (c *Client) Archive(ctx context.Context, id string) error {
	_, err := c.R.Run(ctx, "rm", id)
	return err
}

// Start starts a stopped box.
func (c *Client) Start(ctx context.Context, id string) error {
	_, err := c.R.Run(ctx, "start", id)
	return err
}

// Stop stops a box.
func (c *Client) Stop(ctx context.Context, id string) error {
	_, err := c.R.Run(ctx, "stop", id)
	return err
}

// Send types text into a box's primary terminal.
func (c *Client) Send(ctx context.Context, id, text string) error {
	_, err := c.R.Run(ctx, "send", id, text)
	return err
}

// SendKey presses a key in a box's primary terminal.
func (c *Client) SendKey(ctx context.Context, id, key string) error {
	_, err := c.R.Run(ctx, "send-key", id, key)
	return err
}

// Tag sets KEY=VALUE on a box.
func (c *Client) Tag(ctx context.Context, id, kv string) error {
	_, err := c.R.Run(ctx, "tag", id, kv)
	return err
}

// Untag removes a tag from a box.
func (c *Client) Untag(ctx context.Context, id, key string) error {
	_, err := c.R.Run(ctx, "tag", id, "--rm", key)
	return err
}
