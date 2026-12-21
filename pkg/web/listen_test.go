package web

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeTailscale(t *testing.T, name string, ips []string, err error) {
	t.Helper()
	old := TailscaleSelf
	TailscaleSelf = func(context.Context) (string, []string, error) { return name, ips, err }
	t.Cleanup(func() { TailscaleSelf = old })
}

func TestResolveListen(t *testing.T) {
	ctx := context.Background()
	fakeTailscale(t, "myhost.tail1234.ts.net", []string{"fd7a:115c:a1e0::1", "100.101.102.103"}, nil)

	l, err := ResolveListen(ctx, "127.0.0.1:7777", nil)
	require.NoError(t, err)
	assert.Equal(t, Listen{Addr: "127.0.0.1:7777"}, l)

	l, err = ResolveListen(ctx, "localhost", []string{"guppi.rex.example"})
	require.NoError(t, err)
	assert.Equal(t, Listen{Addr: "localhost:7777", Hosts: []string{"guppi.rex.example"}}, l)

	l, err = ResolveListen(ctx, "tailscale", nil)
	require.NoError(t, err)
	assert.Equal(t, "100.101.102.103:7777", l.Addr)
	assert.Equal(t, []string{"myhost.tail1234.ts.net", "myhost", "100.101.102.103"}, l.Hosts)

	l, err = ResolveListen(ctx, "tailscale:8080", nil)
	require.NoError(t, err)
	assert.Equal(t, "100.101.102.103:8080", l.Addr)

	l, err = ResolveListen(ctx, "[fd7a:115c:a1e0::1]:7777", nil)
	require.NoError(t, err)
	assert.Equal(t, "[fd7a:115c:a1e0::1]:7777", l.Addr)
	assert.Contains(t, l.Hosts, "fd7a:115c:a1e0::1")

	for _, bad := range []string{"0.0.0.0:7777", ":7777", "192.168.1.5:7777", "example.com:7777"} {
		_, err := ResolveListen(ctx, bad, nil)
		assert.True(t, errors.Is(err, ErrNotLocal), bad)
	}
}

func TestResolveListens(t *testing.T) {
	fakeTailscale(t, "myhost.tail1234.ts.net", []string{"100.101.102.103"}, nil)
	addrs, hosts, err := ResolveListens(context.Background(), []string{"127.0.0.1:7777", "tailscale"}, []string{"fwd.example"})
	require.NoError(t, err)
	assert.Equal(t, []string{"127.0.0.1:7777", "100.101.102.103:7777"}, addrs)
	assert.Equal(t, []string{"fwd.example", "myhost.tail1234.ts.net", "myhost", "100.101.102.103"}, hosts)
}

func TestResolveListenNoTailscale(t *testing.T) {
	fakeTailscale(t, "", nil, errors.New("tailscale status: not running"))
	_, err := ResolveListen(context.Background(), "tailscale", nil)
	assert.ErrorContains(t, err, "not running")
	// A tailnet address still works: its names are only a convenience.
	l, err := ResolveListen(context.Background(), "100.101.102.103:7777", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"100.101.102.103"}, l.Hosts)
}

func TestAllowedHosts(t *testing.T) {
	h := Handler(Options{API: http.NotFoundHandler(), Hosts: []string{"myhost.tail1234.ts.net", "myhost", "100.101.102.103"}})
	for host, want := range map[string]int{
		"127.0.0.1:7777":                http.StatusOK,
		"localhost:9999":                http.StatusOK, // a port forward's local port
		"myhost.tail1234.ts.net:7777": http.StatusOK,
		"MYHOST:7777":                 http.StatusOK,
		"100.101.102.103:7777":           http.StatusOK,
		"evil.example:7777":             http.StatusMisdirectedRequest,
		"myhost.evil.example":         http.StatusMisdirectedRequest,
	} {
		assert.Equal(t, want, do(h, "GET", "/", host, nil).Code, host)
	}
	w := do(h, "GET", "/", "guppi.rex.example", nil)
	assert.Contains(t, w.Body.String(), "--allow-host guppi.rex.example")
}
