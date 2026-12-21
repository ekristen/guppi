// Package tui is guppi's terminal dashboard: the pipeline as the daemon sees it
// (items by stage, what waits on the operator, the persona boxes, the log), read through the
// control API. Its one write is pause/resume of the policy. Per-box work belongs to
// `discobox attach BOX`; the dashboard only names the box.
package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ekristen/guppi/pkg/rex"
	"github.com/ekristen/guppi/pkg/state"
)

// Source is what the dashboard reads from: the daemon's API client.
type Source interface {
	Pause(ctx context.Context) (*state.Snapshot, error)
	Resume(ctx context.Context) (*state.Snapshot, error)
}

// Panels.
const (
	Board = iota
	Waiting
	Boxes
	Log
	Shift
	nPanels
)

var panelNames = [nPanels]string{"Board", "Waiting on you", "Boxes", "Log", "Shift"}

// Stages is the pipeline's order, which sorts items within a group.
var Stages = []string{"triage", "idea", "requested", "research", "drafted", "repro", "backlog",
	"implement", "review", "qa", "merge"}

// The board's groups, in the order it shows them: what needs the operator first.
const (
	gWaiting = iota
	gStuck
	gWorking
	gQueued
	gOther
)

var groupNames = map[int]string{
	gWaiting: "◆ Waiting on you", gStuck: "! Stuck", gWorking: "● Working", gQueued: "◌ Queued", gOther: "○ Idle",
}

var groupStyle = map[int]lipgloss.Style{
	gWaiting: yellow.Bold(true), gStuck: red, gWorking: cyan.Bold(true), gQueued: blue.Bold(true), gOther: dim.Bold(true),
}

// group is where an item stands, from the dispatcher's last step on it.
func group(it state.Item) int {
	switch {
	case it.Waiting != "" || it.Kind == state.KindOperator:
		return gWaiting
	case it.Kind == "stale" || it.Kind == "error":
		return gStuck
	case it.Kind == "working" || it.Kind == "launched" || (it.Box != "" && it.Claimed):
		return gWorking
	case it.Kind == "ready" || it.Kind == "gate" || it.Kind == "held":
		return gQueued
	}
	return gOther
}

type changeMsg state.Change

type closedMsg struct{}

type tickMsg time.Time

type pauseMsg struct {
	paused bool
	snap   *state.Snapshot
	err    error
}

// Model is the dashboard's state.
type Model struct {
	src     Source
	changes <-chan state.Change
	rex     *rex.Reporter
	now     func() time.Time

	snap      *state.Snapshot
	connected bool
	everSeen  bool

	panel   int
	cursor  [nPanels]int
	logBack int // lines scrolled up from the newest
	detail  bool
	confirm string // "pause" or "resume" while asking
	footer  string

	width, height int
}

// New returns a model reading changes from ch. rep may be nil (no Rex records).
func New(src Source, ch <-chan state.Change, rep *rex.Reporter) Model {
	return Model{src: src, changes: ch, rex: rep, now: time.Now, width: 100, height: 30}
}

func (m Model) wait() tea.Cmd {
	ch := m.changes
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		c, ok := <-ch
		if !ok {
			return closedMsg{}
		}
		return changeMsg(c)
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Init starts reading changes and the clock.
func (m Model) Init() tea.Cmd { return tea.Batch(m.wait(), tick()) }

// Update handles one message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tickMsg:
		return m, tick()
	case closedMsg:
		m.connected = false
		return m, nil
	case changeMsg:
		return m.apply(state.Change(msg))
	case pauseMsg:
		if msg.err != nil {
			m.footer = "could not " + map[bool]string{true: "pause", false: "resume"}[msg.paused] + ": " + msg.err.Error()
			return m, nil
		}
		m.footer = map[bool]string{true: "policy paused: nothing new launches", false: "policy resumed"}[msg.paused]
		if msg.snap != nil {
			return m.apply(state.Change{Snapshot: msg.snap})
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m Model) apply(c state.Change) (tea.Model, tea.Cmd) {
	cmds := []tea.Cmd{m.wait()}
	switch {
	case c.Snapshot != nil:
		m.snap, m.connected, m.everSeen = c.Snapshot, true, true
		if m.rex != nil {
			if seq := m.rex.Report(m.snap); seq != "" {
				cmds = append(cmds, tea.Raw(seq))
			}
		}
	case c.Event != nil:
		m.connected = true
		if m.snap != nil {
			m.snap.Events = append(m.snap.Events, *c.Event)
			if n := len(m.snap.Events); n > state.MaxEvents {
				m.snap.Events = m.snap.Events[n-state.MaxEvents:]
			}
			if m.logBack > 0 {
				m.logBack++ // keep the same lines in view while scrolled up
			}
		}
	default: // the stream dropped, or the daemon isn't there
		m.connected = false
	}
	m.clamp()
	return m, tea.Batch(cmds...)
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	if m.confirm != "" {
		what := m.confirm
		m.confirm = ""
		if k != "y" && k != "Y" {
			m.footer = what + " canceled"
			return m, nil
		}
		return m, m.setPaused(what == "pause")
	}
	switch k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace":
		m.detail = false
		m.footer = ""
	case "tab", "right", "l":
		m.panel = (m.panel + 1) % nPanels
		m.detail = false
	case "shift+tab", "left", "h":
		m.panel = (m.panel + nPanels - 1) % nPanels
		m.detail = false
	case "1", "2", "3", "4", "5":
		m.panel = int(k[0] - '1')
		m.detail = false
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown":
		m.move(m.bodyHeight())
	case "pgup":
		m.move(-m.bodyHeight())
	case "g", "home":
		m.move(-1 << 20)
	case "G", "end":
		m.move(1 << 20)
	case "enter":
		if it, ok := m.selectedItem(); ok {
			m.detail = !m.detail
			if it.Box != "" {
				m.footer = "discobox attach " + it.Box
			} else {
				m.footer = it.URL
			}
		} else if b, ok := m.selectedBox(); ok {
			m.footer = "discobox attach " + b.ID
		}
	case "p":
		if m.connected {
			m.confirm = "pause"
		}
	case "r":
		if m.connected {
			m.confirm = "resume"
		}
	}
	m.clamp()
	return m, nil
}

func (m Model) setPaused(p bool) tea.Cmd {
	src := m.src
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var s *state.Snapshot
		var err error
		if p {
			s, err = src.Pause(ctx)
		} else {
			s, err = src.Resume(ctx)
		}
		return pauseMsg{paused: p, snap: s, err: err}
	}
}

func (m *Model) move(d int) {
	if m.panel == Log {
		m.logBack -= d
		return
	}
	m.cursor[m.panel] += d // an open item page follows the cursor
}

func (m *Model) clamp() {
	for p := range nPanels {
		n := m.count(p)
		if m.cursor[p] >= n {
			m.cursor[p] = n - 1
		}
		if m.cursor[p] < 0 {
			m.cursor[p] = 0
		}
	}
	maxBack := 0
	if m.snap != nil {
		maxBack = max(0, len(m.snap.Events)-m.bodyHeight())
	}
	m.logBack = min(max(m.logBack, 0), maxBack)
}

func (m Model) count(p int) int {
	switch p {
	case Board:
		return len(m.boardItems())
	case Waiting:
		return len(m.waitingItems())
	case Boxes:
		if m.snap != nil {
			return len(m.snap.Boxes)
		}
	}
	return 0
}

func stage(it state.Item) string { return strings.TrimPrefix(it.Status, "status/") }

// boardItems is every item in board order: by group, then pipeline stage, then number.
func (m Model) boardItems() []state.Item {
	if m.snap == nil {
		return nil
	}
	rank := map[string]int{}
	for i, s := range Stages {
		rank[s] = i
	}
	items := append([]state.Item(nil), m.snap.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		if gi, gj := group(items[i]), group(items[j]); gi != gj {
			return gi < gj
		}
		ri, ok := rank[stage(items[i])]
		if !ok {
			ri = len(Stages)
		}
		rj, ok := rank[stage(items[j])]
		if !ok {
			rj = len(Stages)
		}
		if ri != rj {
			return ri < rj
		}
		if stage(items[i]) != stage(items[j]) {
			return stage(items[i]) < stage(items[j])
		}
		return items[i].Number < items[j].Number
	})
	return items
}

func (m Model) waitingItems() []state.Item {
	if m.snap == nil {
		return nil
	}
	w := m.snap.Waiting()
	sort.SliceStable(w, func(i, j int) bool { return w[i].Number < w[j].Number })
	return w
}

func (m Model) selectedItem() (state.Item, bool) {
	var items []state.Item
	switch m.panel {
	case Board:
		items = m.boardItems()
	case Waiting:
		items = m.waitingItems()
	default:
		return state.Item{}, false
	}
	c := m.cursor[m.panel]
	if c < 0 || c >= len(items) {
		return state.Item{}, false
	}
	return items[c], true
}

func (m Model) selectedBox() (state.Box, bool) {
	if m.panel != Boxes || m.snap == nil {
		return state.Box{}, false
	}
	c := m.cursor[Boxes]
	if c < 0 || c >= len(m.snap.Boxes) {
		return state.Box{}, false
	}
	return m.snap.Boxes[c], true
}

// bodyHeight is the lines a panel has: the screen less header, tabs and footer.
func (m Model) bodyHeight() int { return max(3, m.height-len(m.header())-3) }

// ago is a short duration since t.
func ago(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
