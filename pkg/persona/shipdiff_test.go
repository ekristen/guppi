package persona

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShippedDiff(t *testing.T) {
	soul := "# Soul\n\nShipped.\n"
	shipped := fstest.MapFS{
		"personas/reviewer/soul.md":      {Data: []byte(soul)},
		"personas/reviewer/persona.yaml": {Data: []byte("model: x\n")},
	}
	root := t.TempDir()
	dir := filepath.Join(root, "personas", "reviewer")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "soul.md"), []byte(soul), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "persona.yaml"), []byte("model: y\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "local.md"), []byte("Added.\n"), 0o600))

	text, err := ShippedDiff(root, shipped)
	require.NoError(t, err)
	assert.Empty(t, text, "a copy, unedited, is the shipped file; persona.yaml merges and local.md adds")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "soul.md"), []byte(soul+"Mine.\n"), 0o600))
	text, err = ShippedDiff(root, shipped)
	require.NoError(t, err)
	assert.Contains(t, text, "--- shipped/personas/reviewer/soul.md\n+++ personas/reviewer/soul.md\n")
	assert.Contains(t, text, "+Mine.\n")
}
