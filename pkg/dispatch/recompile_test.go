package dispatch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
)

// TestRecompile runs on a real configuration (GUPPI_PARITY_ROOT), copied: compiles
// on the first call, not again until an input changes, and keeps dist/ and the
// snapshot launches read when a change fails the check.
func TestRecompile(t *testing.T) {
	src := os.Getenv("GUPPI_PARITY_ROOT")
	if src == "" {
		t.Skip("set GUPPI_PARITY_ROOT to a configuration directory")
	}
	root := t.TempDir()
	require.NoError(t, config.CopyInputs(src, root))
	require.NoError(t, config.SetRoot(root))
	config.SetCache(t.TempDir())
	t.Cleanup(func() { config.SetCache("") })
	d := &Dispatcher{}
	launch := filepath.Join(config.DistDir(), "bob", "launch.sh")

	did, err := d.Recompile()
	require.NoError(t, err)
	assert.True(t, did, "the first call compiles")
	assert.FileExists(t, launch)
	assert.NoDirExists(t, filepath.Join(root, "dist"), "the configuration is only read")
	assert.NoDirExists(t, filepath.Join(root, "roles", "projects"))
	snap := filepath.Join(config.SnapshotDir(), "personas", "bob", "persona.yaml")
	assert.FileExists(t, snap, "the checked inputs are installed")
	assert.NoDirExists(t, filepath.Join(config.SnapshotDir(), "roles", "projects"), "inputs only")

	did, err = d.Recompile()
	require.NoError(t, err)
	assert.False(t, did, "nothing changed")

	// A persona naming a skill that doesn't exist fails the check: dist/ stays.
	man := filepath.Join(root, "personas", "bob", "persona.yaml")
	b, err := os.ReadFile(man)
	require.NoError(t, err)
	before, err := os.ReadFile(launch)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(man, append(b, []byte("\n# changed\n")...), 0o600))
	bad := filepath.Join(root, "skills", "fj", "SKILL.md")
	fj, err := os.ReadFile(bad)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(bad, []byte("no frontmatter\n"), 0o600))
	did, err = d.Recompile()
	assert.False(t, did)
	assert.ErrorContains(t, err, "keeping the last compile")
	after, err := os.ReadFile(launch)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	got, err := os.ReadFile(snap)
	require.NoError(t, err)
	assert.Equal(t, b, got, "the refused edit to bob's persona.yaml reaches no launch")
	did, err = d.Recompile()
	assert.NoError(t, err, "a refused change isn't retried")
	assert.False(t, did)

	// Fixed: it compiles again.
	require.NoError(t, os.WriteFile(bad, fj, 0o600))
	did, err = d.Recompile()
	require.NoError(t, err)
	assert.True(t, did)
	got, err = os.ReadFile(snap)
	require.NoError(t, err)
	assert.Contains(t, string(got), "# changed", "the checked edit is in the snapshot")
}
