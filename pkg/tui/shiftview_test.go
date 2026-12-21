package tui

import (
	"os"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
)

func TestShiftPanel(t *testing.T) {
	m := model(t, &fakeSrc{})
	for _, w := range []int{160, 90} {
		m.width, m.height = w, 44
		p, _ := press(t, m, "5")
		out := plain(p.Render())
		assert.Equal(t, Shift, p.panel)
		if path := os.Getenv("GUPPI_TUI_DUMP"); path != "" {
			_ = os.WriteFile(path+"."+map[int]string{160: "wide", 90: "narrow"}[w], []byte(out), 0o600)
		}
		assert.Contains(t, out, "5 Shift")
		assert.Contains(t, out, "launch 60%")
		assert.Contains(t, out, "pause 85%")
		assert.Contains(t, out, "3 merged")
		assert.Contains(t, out, "1 handed to the operator")
		for _, l := range strings.Split(out, "\n") {
			assert.LessOrEqual(t, lipgloss.Width(l), w, l)
		}
		if w == 160 {
			assert.Contains(t, out, "IMPLEMENT")
			assert.Contains(t, out, "DONE 2")
			assert.Contains(t, out, "#1095")
		} else {
			assert.Contains(t, out, "Done")
			assert.Contains(t, out, "aws-nuke#1095")
		}
	}
}
