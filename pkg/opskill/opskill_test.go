package opskill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstall(t *testing.T) {
	dir := t.TempDir()
	did, err := Install(dir, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"wrote " + filepath.Join(dir, "guppi-setup", "SKILL.md")}, did)
	data, _ := os.ReadFile(filepath.Join(dir, "guppi-setup", "SKILL.md"))
	assert.True(t, strings.HasPrefix(string(data), "---\nname: guppi-setup\n"))

	did, err = Install(dir, false)
	require.NoError(t, err)
	assert.Contains(t, did[0], "unchanged")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "guppi-setup", "SKILL.md"), []byte("mine"), 0o644))
	_, err = Install(dir, false)
	assert.ErrorContains(t, err, "--force")
	_, err = Install(dir, true)
	require.NoError(t, err)
}
