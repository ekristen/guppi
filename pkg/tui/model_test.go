package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/rex"
	"github.com/ekristen/guppi/pkg/state"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;:?]*[A-Za-z]`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func canned() *state.Snapshot { return DemoSnapshot(now) }

type fakeSrc struct{ paused []bool }

func (s *fakeSrc) Pause(context.Context) (*state.Snapshot, error) {
	s.paused = append(s.paused, true)
	sn := canned()
	sn.Policy.Paused = true
	return sn, nil
}

func (s *fakeSrc) Resume(context.Context) (*state.Snapshot, error) {
	s.paused = append(s.paused, false)
	return canned(), nil
}

func model(t *testing.T, src Source) Model {
	t.Helper()
	m := New(src, nil, nil)
	m.now = func() time.Time { return now }
	m.width, m.height = 140, 30
	nm, _ := m.Update(changeMsg(state.Change{Snapshot: canned()}))
	return nm.(Model)
}

func press(t *testing.T, m Model, keys ...string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		var nm tea.Model
		msg := tea.KeyPressMsg{Text: k, Code: first(k)}
		switch k {
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		}
		nm, cmd = m.Update(msg)
		m = nm.(Model)
	}
	return m, cmd
}

func TestBoard(t *testing.T) {
	m := model(t, nil)
	out := plain(m.Render())
	assert.Contains(t, out, "guppi  lab · policy on")
	assert.Contains(t, out, "33%")
	assert.Contains(t, out, "pace 17%")
	assert.Contains(t, out, "gate ● open")
	assert.Contains(t, out, "boxes ■■□ 2/3")
	assert.Contains(t, out, "pass 20s ago")
	assert.Contains(t, out, "◆ 1 waiting on you")
	assert.Contains(t, out, "Waiting on you (1)")
	// groups in order: what needs the operator first, idle last
	w, s, wk, q, i := strings.Index(out, "◆ Waiting on you"), strings.Index(out, "! Stuck"),
		strings.Index(out, "● Working"), strings.Index(out, "◌ Queued"), strings.Index(out, "○ Idle")
	assert.True(t, w >= 0 && w < s && s < wk && wk < q && q < i, out)
	// the track: passed, sent back twice through review, waiting at merge
	assert.Contains(t, out, "✓ intake ── ✓ implement ── ↺ review×2 ── ✓ qa ── ◆ merge")
	assert.Contains(t, out, "garfield 6m")
	assert.Contains(t, out, "round 2/3")
	for _, l := range strings.Split(m.Render(), "\n") {
		assert.LessOrEqual(t, len([]rune(plain(l))), 140)
	}
}

func TestItemPage(t *testing.T) {
	m := model(t, nil)
	// board order: #1109 (waiting), #1097 (stuck), #989, #1108 (working)
	m, _ = press(t, m, "down", "down", "down", "enter")
	out := plain(m.Render())
	assert.Contains(t, out, "#1108 S3 lister skips versioned buckets")
	assert.Contains(t, out, "discobox attach sbx_abc")
	assert.Contains(t, out, "History")
	assert.Contains(t, out, "Reproduction: CONFIRMED")
	// the page follows the cursor, and esc goes back to the board
	m, _ = press(t, m, "k")
	assert.Contains(t, plain(m.Render()), "#989 Add BedrockImportedModel resource type")
	m, _ = press(t, m, "esc")
	assert.Contains(t, plain(m.Render()), "● Working")
}

func TestPanels(t *testing.T) {
	m := model(t, nil)
	m, _ = press(t, m, "2")
	out := plain(m.Render())
	assert.Contains(t, out, "authorized by the operator, who merges it")
	assert.Contains(t, out, "https://forge.example.com/lab/aws-nuke/issues/1109")
	assert.NotContains(t, out, "CloudWatch log groups")

	m, _ = press(t, m, "3")
	out = plain(m.Render())
	assert.Contains(t, out, "sbx_abc")
	assert.Contains(t, out, "review")

	m, _ = press(t, m, "tab")
	out = plain(m.Render())
	assert.Contains(t, out, "launched: garfield for status/review")
	assert.Contains(t, out, "launched: bob")
	assert.Less(t, strings.Index(out, "launched:"), strings.Index(out, "operator: authorized"), "newest at the bottom")
}

func TestPauseNeedsConfirmation(t *testing.T) {
	src := &fakeSrc{}
	m := model(t, src)
	m, cmd := press(t, m, "p")
	assert.Nil(t, cmd)
	assert.Contains(t, plain(m.Render()), "pause the policy?  y / n")
	m, _ = press(t, m, "n")
	assert.Empty(t, src.paused)
	assert.Contains(t, plain(m.Render()), "pause canceled")

	m, _ = press(t, m, "p")
	m, cmd = press(t, m, "y")
	require.NotNil(t, cmd)
	msg := cmd()
	nm, _ := m.Update(msg)
	m = nm.(Model)
	assert.Equal(t, []bool{true}, src.paused)
	out := plain(m.Render())
	assert.Contains(t, out, "PAUSED")
	assert.Contains(t, out, "policy paused: nothing new launches")
}

func TestDisconnected(t *testing.T) {
	m := New(nil, nil, nil)
	m.now = func() time.Time { return now }
	assert.Contains(t, plain(m.Render()), "daemon not reachable")
	m = model(t, nil)
	nm, _ := m.Update(changeMsg(state.Change{}))
	assert.Contains(t, plain(nm.(Model).Render()), "disconnected")
}

func TestRexRecordsGoThroughRaw(t *testing.T) {
	rep := rex.NewReporter()
	rep.Now = func() time.Time { return now }
	m := New(nil, nil, rep)
	_, cmd := m.Update(changeMsg(state.Change{Snapshot: canned()}))
	require.NotNil(t, cmd)
	found := false
	for _, msg := range runBatch(cmd) {
		if raw, ok := msg.(tea.RawMsg); ok {
			s := raw.Msg.(string)
			assert.Contains(t, s, "\x1b]7501;")
			assert.Contains(t, s, "id=item/aws-nuke-1109")
			found = true
		}
	}
	assert.True(t, found)
}

func first(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// runBatch runs a command and any batch it returns, skipping ones that block.
func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(100 * time.Millisecond):
		return nil
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, runBatch(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}
