package dispatch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/notify"
)

func TestLoginTarget(t *testing.T) {
	hs, key, err := loginTarget(nil, "", "https://m.example", "matrix-guppi-token")
	require.NoError(t, err)
	assert.Equal(t, []string{"https://m.example", "matrix-guppi-token"}, []string{hs, key})
	_, _, err = loginTarget(nil, "", "", "matrix-guppi-token")
	assert.ErrorContains(t, err, "give --homeserver")
	_, _, err = loginTarget(nil, "", "https://m.example", "../escape")
	assert.ErrorContains(t, err, "a file name under .keys/")

	one := &notify.Config{Channels: []notify.ChannelConfig{
		{Name: "room", Kind: notify.KindMatrix, Homeserver: "https://a", Token: "tok-a"},
		{Name: "team", Kind: notify.KindSlack}}}
	hs, key, err = loginTarget(one, "", "https://ignored", "ignored")
	require.NoError(t, err)
	assert.Equal(t, []string{"https://a", "tok-a"}, []string{hs, key})
	_, _, err = loginTarget(one, "nope", "", "")
	assert.ErrorContains(t, err, `no Matrix channel "nope"`)

	two := &notify.Config{Channels: append(one.Channels, notify.ChannelConfig{Name: "ops", Kind: notify.KindMatrix,
		Homeserver: "https://b", Token: "tok-b"})}
	_, _, err = loginTarget(two, "", "", "")
	assert.ErrorContains(t, err, "--channel")
	hs, _, err = loginTarget(two, "ops", "", "")
	require.NoError(t, err)
	assert.Equal(t, "https://b", hs)
}

func TestWriteKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".keys", "matrix-guppi-token")
	require.NoError(t, writeKey(p, "syt_1"))
	require.NoError(t, writeKey(p, "syt_2"))
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, "syt_2\n", string(b))
	fi, err := os.Stat(p)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
}
