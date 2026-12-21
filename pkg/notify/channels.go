package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// post sends a JSON body and returns the response body, or an error with the
// status and the first of the answer.
func post(ctx context.Context, cl *http.Client, method, u, token string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return out, nil
}

// Matrix posts to one room through the client-server API, as the bot whose
// access token it holds: an alert as m.text (which notifies), a notice as
// m.notice (which, by default, doesn't). Every later message about an item goes in
// the thread its first one started.
type Matrix struct {
	ChannelName string
	Homeserver  string // https://matrix.example
	Room        string // the room ID, !abc:server
	Token       string
	HTTP        *http.Client
	txn         atomic.Uint64
}

func (mx *Matrix) Name() string { return mx.ChannelName }

func (mx *Matrix) Send(ctx context.Context, m Message) (string, error) {
	msgtype := "m.notice"
	if m.Loud {
		msgtype = "m.text"
	}
	plain := m.Head
	htm := "<b>" + html.EscapeString(m.Head) + "</b>"
	for _, line := range strings.Split(m.Body, "\n") {
		if line == "" {
			continue
		}
		plain += "\n" + line
		if strings.HasPrefix(line, "https://") {
			htm += "<br><a href=\"" + html.EscapeString(line) + "\">" + html.EscapeString(line) + "</a>"
		} else {
			htm += "<br>" + html.EscapeString(line)
		}
	}
	content := map[string]any{"msgtype": msgtype, "body": plain, "format": "org.matrix.custom.html",
		"formatted_body": htm}
	if m.Thread != "" {
		content["m.relates_to"] = map[string]any{"rel_type": "m.thread", "event_id": m.Thread,
			"is_falling_back": true, "m.in_reply_to": map[string]string{"event_id": m.Thread}}
	}
	txn := fmt.Sprintf("guppi-%d-%d", time.Now().UnixNano(), mx.txn.Add(1))
	u := fmt.Sprintf("%s/_matrix/client/v3/rooms/%s/send/m.room.message/%s", strings.TrimRight(mx.Homeserver, "/"),
		url.PathEscape(mx.Room), url.PathEscape(txn))
	out, err := post(ctx, mx.HTTP, http.MethodPut, u, mx.Token, content)
	if err != nil {
		return "", err
	}
	if m.Ref == "" || m.Thread != "" {
		return m.Thread, nil
	}
	var r struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return "", fmt.Errorf("matrix: the send's answer: %w", err)
	}
	return r.EventID, nil // the item's first message: its thread from here on
}

// Joiner is a channel that has to join where it sends first: a Matrix bot invited to
// its room.
type Joiner interface {
	Join(ctx context.Context) error
}

// Join accepts the bot's invitation to the room, or does nothing if it is already in it.
func (mx *Matrix) Join(ctx context.Context) error {
	u := fmt.Sprintf("%s/_matrix/client/v3/rooms/%s/join", strings.TrimRight(mx.Homeserver, "/"), url.PathEscape(mx.Room))
	_, err := post(ctx, mx.HTTP, http.MethodPost, u, mx.Token, map[string]any{})
	return err
}

// Webhook is a channel kind guppi recognizes and doesn't send to yet: Slack and
// Discord, both by incoming webhook when built.
type Webhook struct {
	ChannelName string
	Kind        string
}

func (w *Webhook) Name() string { return w.ChannelName }

func (w *Webhook) Send(context.Context, Message) (string, error) {
	return "", fmt.Errorf("%s: %w", w.Kind, ErrNotBuilt)
}

// Login is a Matrix password login's result.
type Login struct {
	UserID      string `json:"user_id"`
	DeviceID    string `json:"device_id"`
	AccessToken string `json:"access_token"`
}

// MatrixLogin logs USER in with PASSWORD as a new device named DEVICE and returns
// its access token. The password is used once and kept nowhere.
func MatrixLogin(ctx context.Context, cl *http.Client, homeserver, user, password, device string) (Login, error) {
	body := map[string]any{
		"type":                        "m.login.password",
		"identifier":                  map[string]string{"type": "m.id.user", "user": user},
		"password":                    password,
		"initial_device_display_name": device,
	}
	out, err := post(ctx, cl, http.MethodPost, strings.TrimRight(homeserver, "/")+"/_matrix/client/v3/login", "", body)
	if err != nil {
		return Login{}, fmt.Errorf("matrix login: %w", err)
	}
	var l Login
	if err := json.Unmarshal(out, &l); err != nil {
		return Login{}, fmt.Errorf("matrix login: the answer: %w", err)
	}
	if l.AccessToken == "" {
		return Login{}, fmt.Errorf("matrix login: no access token in the answer")
	}
	return l, nil
}

// MatrixLogout ends the device TOKEN belongs to.
func MatrixLogout(ctx context.Context, cl *http.Client, homeserver, token string) error {
	_, err := post(ctx, cl, http.MethodPost, strings.TrimRight(homeserver, "/")+"/_matrix/client/v3/logout", token, map[string]any{})
	return err
}
