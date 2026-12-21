package web

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func listenUnix(t *testing.T, path string) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "unix", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
}

func TestSocketHint(t *testing.T) {
	dir, err := os.MkdirTemp("", "gw") // short: a unix socket path has a length limit
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	lab := filepath.Join(dir, "guppi-lab.sock")

	assert.Empty(t, SocketHint(lab), "no daemon anywhere")
	listenUnix(t, filepath.Join(dir, "guppi-oss.sock"))
	assert.Equal(t, "a daemon answers for another portfolio: start guppi web with --portfolio oss", SocketHint(lab))

	w := do(Handler(Options{Socket: lab}), "GET", "/v1/state", "127.0.0.1", nil)
	assert.Equal(t, http.StatusBadGateway, w.Code)
	assert.Contains(t, w.Body.String(), "--portfolio oss")

	listenUnix(t, lab)
	assert.Empty(t, SocketHint(lab), "the asked-for daemon answers")
}
