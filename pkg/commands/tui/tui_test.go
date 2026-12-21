package tui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/state"
)

func TestSummary(t *testing.T) {
	now := time.Now()
	h := 0.25
	var b bytes.Buffer
	Summary(&b, &state.Snapshot{Portfolio: "lab", Version: "x", PassAt: now.Add(-5 * time.Second),
		Policy: state.Policy{Mode: "on", Paused: true},
		Budget: state.Budget{FiveHour: &h, Cap: 3, Working: 1},
		Items: []state.Item{
			{Ref: "lab/r#1", Status: "status/review", Box: "sbx_1", Persona: "garfield"},
			{Ref: "lab/r#2", Status: "status/merge", Waiting: "merge it", URL: "u"},
		}}, now)
	out := b.String()
	assert.Contains(t, out, "policy on, PAUSED")
	assert.Contains(t, out, "5h 25%, 7d ?")
	assert.Contains(t, out, "items: 2 active (review 1, merge 1)")
	assert.Contains(t, out, "working: lab/r#1 review, garfield in sbx_1")
	assert.Contains(t, out, "lab/r#2: merge it  u")
}

func TestPauseWithoutDaemonEditsPolicy(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "portfolios"), 0o700))
	path := filepath.Join(root, "portfolios", "lab.yaml")
	require.NoError(t, os.WriteFile(path, []byte("name: lab\npolicy:\n  # keep me\n  mode: on\n  paused: false\n"), 0o600))
	require.NoError(t, config.SetRoot(root))
	t.Cleanup(func() { _ = config.SetRoot(".") })

	cmd := &cli.Command{Flags: []cli.Flag{socketFlag()}, Action: setPaused(true)}
	require.NoError(t, cmd.Run(context.Background(), []string{"pause", "--socket", filepath.Join(root, "none.sock")}))
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "name: lab\npolicy:\n  # keep me\n  mode: on\n  paused: true\n", string(b))
}

func TestStateWithoutDaemon(t *testing.T) {
	cmd := &cli.Command{Flags: []cli.Flag{socketFlag(), &cli.BoolFlag{Name: "json"}}, Action: runState}
	err := cmd.Run(context.Background(), []string{"state", "--socket", filepath.Join(t.TempDir(), "none.sock")})
	assert.ErrorContains(t, err, "isn't running")
}
