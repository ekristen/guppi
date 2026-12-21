package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"},
		args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}

func writeT(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestVersion(t *testing.T) {
	t.Run("outside git there is no version", func(t *testing.T) {
		commit, dirty, err := Version(t.TempDir())
		require.NoError(t, err)
		assert.Empty(t, commit)
		assert.False(t, dirty)
	})

	root := t.TempDir()
	gitT(t, root, "init", "-q")
	writeT(t, filepath.Join(root, "portfolios/lab.yaml"), "a: 1\n")
	writeT(t, filepath.Join(root, ".gitignore"), "dist/\nroles/projects/\n")
	gitT(t, root, "add", "-A")
	gitT(t, root, "commit", "-qm", "one")
	head := gitT(t, root, "rev-parse", "HEAD")

	commit, dirty, err := Version(root)
	require.NoError(t, err)
	assert.Equal(t, head[:40], commit)
	assert.False(t, dirty)

	writeT(t, filepath.Join(root, "README.md"), "not an input\n")
	writeT(t, filepath.Join(root, "dist/bob/AGENTS.md"), "ignored output\n")
	writeT(t, filepath.Join(root, "roles/projects/x.json"), "{}\n")
	_, dirty, err = Version(root)
	require.NoError(t, err)
	assert.False(t, dirty, "files that aren't inputs, and ignored ones, don't make it dirty")

	writeT(t, filepath.Join(root, "skills/new/SKILL.md"), "untracked input\n")
	_, dirty, err = Version(root)
	require.NoError(t, err)
	assert.True(t, dirty, "an untracked input")
	require.NoError(t, os.RemoveAll(filepath.Join(root, "skills")))

	writeT(t, filepath.Join(root, "portfolios/lab.yaml"), "a: 2\n")
	_, dirty, err = Version(root)
	require.NoError(t, err)
	assert.True(t, dirty, "an edited input")

	t.Run("Export writes the commit, not the working tree", func(t *testing.T) {
		out := t.TempDir()
		c, err := ResolveRef(root, "HEAD")
		require.NoError(t, err)
		require.NoError(t, Export(root, c, out))
		b, err := os.ReadFile(filepath.Join(out, "portfolios/lab.yaml"))
		require.NoError(t, err)
		assert.Equal(t, "a: 1\n", string(b))
	})

	t.Run("a bad ref", func(t *testing.T) {
		_, err := ResolveRef(root, "nope")
		assert.Error(t, err)
	})
}

func TestExportSubdirectory(t *testing.T) {
	repo := t.TempDir()
	gitT(t, repo, "init", "-q")
	writeT(t, filepath.Join(repo, "cfg/portfolios/lab.yaml"), "a: 1\n")
	writeT(t, filepath.Join(repo, "other.txt"), "x\n")
	gitT(t, repo, "add", "-A")
	gitT(t, repo, "commit", "-qm", "one")
	root := filepath.Join(repo, "cfg")
	c, err := ResolveRef(root, "HEAD")
	require.NoError(t, err)
	out := t.TempDir()
	require.NoError(t, Export(root, c, out))
	_, err = os.Stat(filepath.Join(out, "portfolios/lab.yaml"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(out, "other.txt"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}
