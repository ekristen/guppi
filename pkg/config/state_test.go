package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStateDir(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	t.Setenv("GUPPI_STATE", "")
	assert.Equal(t, filepath.Join(base, "guppi"), StateDir())
	assert.Equal(t, StateDir(), WatchLockDir())

	t.Setenv("GUPPI_STATE", "/elsewhere")
	assert.Equal(t, "/elsewhere", StateDir())
	assert.Equal(t, filepath.Join(base, "guppi"), WatchLockDir(), "the lock ignores GUPPI_STATE")
}
