package tui

import (
	"os"
	"testing"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// TestDump writes the demo's screens to $GUPPI_TUI_DUMP, for a look at the layout.
func TestDump(t *testing.T) {
	path := os.Getenv("GUPPI_TUI_DUMP")
	if path == "" {
		t.Skip("set GUPPI_TUI_DUMP")
	}
	m := New(demoSrc{}, nil, nil)
	m.now = func() time.Time { return now }
	m.width, m.height = 150, 40
	nm, _ := m.Update(changeMsg(state.Change{Snapshot: DemoSnapshot(now)}))
	m = nm.(Model)
	var out string
	out += m.Render() + "\n\n=====\n\n"
	p, _ := press(t, m, "enter")
	out += p.Render() + "\n\n=====\n\n"
	p, _ = press(t, m, "down", "down", "down", "down", "enter")
	out += p.Render() + "\n\n=====\n\n"
	p, _ = press(t, m, "3")
	out += p.Render() + "\n\n=====\n\n"
	p, _ = press(t, m, "4")
	out += p.Render() + "\n"
	if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}
}
