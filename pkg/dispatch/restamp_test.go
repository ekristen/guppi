package dispatch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/persona"
)

func TestRestamp(t *testing.T) {
	root := t.TempDir()
	config.SetCache(t.TempDir())
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t",
			"-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "portfolios"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "portfolios/lab.yaml"), []byte("a: 1\n"), 0o600))
	git("add", "-A")
	git("commit", "-qm", "one")
	first := git("rev-parse", "HEAD")

	// Built from an edit not yet committed...
	require.NoError(t, os.WriteFile(filepath.Join(root, "portfolios/lab.yaml"), []byte("a: 2\n"), 0o600))
	h, err := config.InputsHash(root)
	require.NoError(t, err)
	require.NoError(t, persona.WriteBuildInfo(config.CacheDir(), persona.BuildInfo{Commit: first, Dirty: true, Inputs: h}))

	// ...then committed as it was built: the record names the new commit, clean.
	git("commit", "-qam", "two")
	require.NoError(t, restamp(root, h))
	info, err := persona.ReadBuildInfo(config.CacheDir())
	require.NoError(t, err)
	assert.Equal(t, persona.BuildInfo{Commit: git("rev-parse", "HEAD"), Inputs: h}, info)

	// A record of other inputs is left for the rebuild.
	require.NoError(t, persona.WriteBuildInfo(config.CacheDir(), persona.BuildInfo{Commit: first, Inputs: "other"}))
	require.NoError(t, restamp(root, h))
	info, err = persona.ReadBuildInfo(config.CacheDir())
	require.NoError(t, err)
	assert.Equal(t, first, info.Commit)
}
