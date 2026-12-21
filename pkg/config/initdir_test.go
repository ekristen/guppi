package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInit(t *testing.T) {
	from, dir := t.TempDir(), t.TempDir()
	for p, c := range map[string]string{
		"portfolios/lab.yaml": "name: lab\n", "usage.json": "{}\n", "skills/fj/SKILL.md": "x",
		"docs/labels.md": "not copied", "docs/other.md": "not copied", "scripts/x": "not copied",
		".keys/forgejo-guppi-token": "t", ".keys/forgejo-bob-token": "not copied", "skills/fj/.git/HEAD": "skip",
	} {
		require.NoError(t, os.MkdirAll(filepath.Join(from, filepath.Dir(p)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(from, p), []byte(c), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "auth.json"), []byte("{}"), 0o600))

	res, err := Init(from, dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"skills", "portfolios", "usage.json"}, res.Copied)
	assert.Equal(t, []string{"forgejo-guppi-token"}, res.Keys)
	assert.Empty(t, res.Missing)
	for _, p := range []string{"portfolios/lab.yaml", "usage.json", "skills/fj/SKILL.md", ".gitignore", "auth.json"} {
		assert.FileExists(t, filepath.Join(dir, p))
	}
	for _, p := range []string{"docs/labels.md", "docs/other.md", "scripts", ".keys/forgejo-bob-token", "skills/fj/.git"} {
		assert.NoFileExists(t, filepath.Join(dir, p))
	}
	fi, err := os.Stat(filepath.Join(dir, ".keys", "forgejo-guppi-token"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())

	_, err = Init(from, dir)
	assert.ErrorContains(t, err, "already has")
	_, err = Init(from, from)
	assert.Error(t, err)
}
