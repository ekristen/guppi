package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type seen struct {
	method, path, auth string
	body               map[string]any
}

func server(t *testing.T, answer string) (*httptest.Server, *[]seen) {
	t.Helper()
	var got []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		got = append(got, seen{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), m})
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestMatrix(t *testing.T) {
	srv, got := server(t, `{"event_id":"$root"}`)
	mx := &Matrix{ChannelName: "room", Homeserver: srv.URL, Room: "!abc:example.org", Token: "syt_1", HTTP: srv.Client()}
	thread, err := mx.Send(context.Background(), Message{Event: Event{Kind: KindWaiting, Ref: "o/r#1"},
		Head: "[oss] o/r#1: waits on the operator", Body: "approve <it>\nhttps://x/1", Loud: true})
	require.NoError(t, err)
	assert.Equal(t, "$root", thread, "an item's first message starts its thread")
	s := (*got)[0]
	assert.Equal(t, "PUT", s.method)
	assert.True(t, strings.HasPrefix(s.path, "/_matrix/client/v3/rooms/%21abc:example.org/send/m.room.message/guppi-"), s.path)
	assert.Equal(t, "Bearer syt_1", s.auth)
	assert.Equal(t, "m.text", s.body["msgtype"])
	assert.Contains(t, s.body["formatted_body"], "approve &lt;it&gt;")
	assert.Contains(t, s.body["formatted_body"], `<a href="https://x/1">`)

	thread, err = mx.Send(context.Background(), Message{Event: Event{Kind: KindNotWaiting, Ref: "o/r#1"},
		Head: "[oss] o/r#1: no longer waits", Thread: "$root"})
	require.NoError(t, err)
	assert.Equal(t, "$root", thread)
	s = (*got)[1]
	assert.Equal(t, "m.notice", s.body["msgtype"])
	rel := s.body["m.relates_to"].(map[string]any)
	assert.Equal(t, "m.thread", rel["rel_type"])
	assert.Equal(t, "$root", rel["event_id"])
}

func TestMatrixJoin(t *testing.T) {
	srv, got := server(t, `{"room_id":"!abc:example.org"}`)
	mx := &Matrix{ChannelName: "room", Homeserver: srv.URL, Room: "!abc:example.org", Token: "syt_1", HTTP: srv.Client()}
	require.NoError(t, mx.Join(context.Background()))
	assert.Equal(t, "POST", (*got)[0].method)
	assert.Equal(t, "/_matrix/client/v3/rooms/%21abc:example.org/join", (*got)[0].path)
}

func TestMatrixLogin(t *testing.T) {
	srv, got := server(t, `{"user_id":"@guppi:example.org","device_id":"DEV1","access_token":"syt_new"}`)
	l, err := MatrixLogin(context.Background(), srv.Client(), srv.URL, "guppi", "hunter2", "guppi (oss)")
	require.NoError(t, err)
	assert.Equal(t, Login{UserID: "@guppi:example.org", DeviceID: "DEV1", AccessToken: "syt_new"}, l)
	s := (*got)[0]
	assert.Equal(t, "/_matrix/client/v3/login", s.path)
	assert.Empty(t, s.auth)
	assert.Equal(t, "m.login.password", s.body["type"])
	assert.Equal(t, "guppi (oss)", s.body["initial_device_display_name"])

	require.NoError(t, MatrixLogout(context.Background(), srv.Client(), srv.URL, "syt_old"))
	assert.Equal(t, "/_matrix/client/v3/logout", (*got)[1].path)
	assert.Equal(t, "Bearer syt_old", (*got)[1].auth)

	bad, _ := server(t, `{}`)
	_, err = MatrixLogin(context.Background(), bad.Client(), bad.URL, "guppi", "x", "d")
	assert.ErrorContains(t, err, "no access token")
}

func TestSendError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "forbidden topic", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	mx := &Matrix{ChannelName: "room", Homeserver: srv.URL, Room: "!a:b", Token: "t", HTTP: srv.Client()}
	_, err := mx.Send(context.Background(), Message{Head: "x"})
	require.ErrorContains(t, err, "HTTP 403: forbidden topic")
}

func TestStubs(t *testing.T) {
	_, err := (&Webhook{ChannelName: "team", Kind: KindSlack}).Send(context.Background(), Message{})
	assert.ErrorIs(t, err, ErrNotBuilt)
}

func TestConfigCheck(t *testing.T) {
	has := func(name string) bool { return name == "matrix-guppi-token" }
	good := &Config{QuietHours: "22:00-07:00", Timezone: "America/Denver", Channels: []ChannelConfig{
		{Name: "room", Kind: KindMatrix, Homeserver: "https://m.example", Room: "!a:m.example", Token: "matrix-guppi-token"},
		{Name: "quiet", Kind: KindMatrix, Homeserver: "https://m.example", Room: "!b:m.example", Token: "matrix-guppi-token",
			Detail: "minimal"},
	}}
	assert.Empty(t, good.Check(has))

	bad := &Config{QuietHours: "late", Channels: []ChannelConfig{
		{Name: "Phone", Kind: KindMatrix, Homeserver: "m.example", Room: "!a:m.example", Token: "/etc/passwd"},
		{Name: "room", Kind: KindMatrix, Homeserver: "https://m.example", Room: "#alias:m.example", Token: "missing"},
		{Name: "team", Kind: KindSlack, Webhook: "slack-hook"},
		{Name: "x", Kind: "email"},
	}}
	msgs := strings.Join(bad.Check(has), "\n")
	for _, want := range []string{`quiet_hours "late"`, "name must be lowercase", "homeserver must be an http(s) URL",
		"not a secret or a path", "room must be a room ID", ".keys/missing is missing",
		"slack is not built yet", `kind "email"`} {
		assert.Contains(t, msgs, want)
	}

	h, err := Build(good, "oss", t.TempDir(), func(name string) (string, error) { return "tok-" + name, nil })
	require.NoError(t, err)
	require.Len(t, h.Channels, 2)
	assert.False(t, h.Channels[0].Minimal)
	assert.True(t, h.Channels[1].Minimal)
	assert.Equal(t, "tok-matrix-guppi-token", h.Channels[0].N.(*Matrix).Token)
	_, err = Build(&Config{Channels: []ChannelConfig{{Name: "x", Kind: "ntfy"}}}, "oss", t.TempDir(), nil)
	assert.ErrorContains(t, err, `kind "ntfy" is not one of matrix, slack, discord`)
	_, err = Build(bad, "oss", t.TempDir(), nil)
	assert.Error(t, err)
}
