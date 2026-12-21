package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/ekristen/guppi/pkg/shift"
	"github.com/ekristen/guppi/pkg/state"
)

// minColumn is the narrowest a Shift column draws cards in; under it the board is
// one line a column.
const minColumn = 14

var badgeStyle = map[string]lipgloss.Style{
	shift.BadgeWorking:  cyan,
	shift.BadgeHeld:     orange,
	shift.BadgeOperator: yellow.Bold(true),
	shift.BadgeStuck:    red,
}

// badgeText is a card's badge line.
func badgeText(s *state.Snapshot, it state.Item, done bool) string {
	if done {
		return green.Render("✓ " + firstNonEmpty(it.Detail, "closed"))
	}
	switch b := shift.Badge(it); b {
	case shift.BadgeWorking:
		return cyan.Render("● ") + persona(firstNonEmpty(shift.Holder(s, &it), "box"), stage(it))
	case shift.BadgeHeld:
		return orange.Render("‖ held")
	case shift.BadgeOperator:
		return yellow.Bold(true).Render("◆ operator")
	case shift.BadgeStuck:
		return red.Render("! " + it.Kind)
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// shiftView is the Shift panel: the board in seven columns, the boxes, the 5h
// budget against its limits, the shift's totals, and the newest log lines.
func (m Model) shiftView() []string {
	h := m.bodyHeight()
	strip := m.shiftStrip()
	lines := m.shiftBoard(max(3, h-len(strip)-4))
	lines = append(lines, "")
	lines = append(lines, strip...)
	if rest := h - len(lines) - 1; rest > 0 {
		lines = append(lines, "")
		lines = append(lines, m.logTail(rest)...)
	}
	return lines
}

func (m Model) shiftBoard(maxLines int) []string {
	b := shift.Board(m.snap)
	cw := (m.width - (shift.NColumns - 1)) / shift.NColumns
	if cw < minColumn {
		return shiftRows(&b)
	}
	return shiftColumns(m.snap, &b, cw, maxLines)
}

// shiftRows is the narrow board: a line a column.
func shiftRows(b *[shift.NColumns][]state.Item) []string {
	var lines []string
	for c := range shift.NColumns {
		var refs []string
		for _, it := range b[c] {
			mark := ""
			if c != shift.Done {
				if st, ok := badgeStyle[shift.Badge(it)]; ok {
					mark = st.Render("●")
				}
			}
			refs = append(refs, fmt.Sprintf("%s#%d%s", it.Repo, it.Number, mark))
		}
		lines = append(lines, pad(section.Render(shift.Names[c]), 10)+dim.Render(fmt.Sprintf("%2d  ", len(b[c])))+
			strings.Join(refs, " "))
	}
	return lines
}

// shiftColumns is the wide board: cards in columns cw wide, at most maxLines.
func shiftColumns(s *state.Snapshot, b *[shift.NColumns][]state.Item, cw, maxLines int) []string {
	cols := make([][]string, shift.NColumns)
	for c := range shift.NColumns {
		head := strings.ToUpper(shift.Names[c])
		hs := section
		if c == shift.Done {
			hs = green.Bold(true)
		}
		col := []string{hs.Render(head) + dim.Render(fmt.Sprintf(" %d", len(b[c]))), faint.Render(strings.Repeat("─", cw))}
		for _, it := range b[c] {
			done := c == shift.Done
			col = append(col,
				text.Bold(true).Render(cut(it.Repo, cw-1)),
				lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Bold(true).Render(fmt.Sprintf("#%d", it.Number))+
					roundMark(it),
				dim.Render(cut(it.Title, cw)))
			if bt := badgeText(s, it, done); bt != "" {
				col = append(col, trunc(bt, cw))
			}
			col = append(col, "")
		}
		cols[c] = col
	}
	n := 0
	for _, c := range cols {
		n = max(n, len(c))
	}
	n = min(n, maxLines)
	lines := make([]string, n)
	for i := range n {
		parts := make([]string, shift.NColumns)
		for c := range shift.NColumns {
			s := ""
			if i < len(cols[c]) {
				s = cols[c][i]
				if i == n-1 && len(cols[c]) > n {
					s = dim.Render("…")
				}
			}
			parts[c] = pad(trunc(s, cw), cw)
		}
		lines[i] = strings.Join(parts, " ")
	}
	return lines
}

func roundMark(it state.Item) string {
	if it.Round == 0 {
		return ""
	}
	return orange.Render(fmt.Sprintf(" ↺%d/%d", it.Round, it.MaxRounds))
}

// shiftStrip is the boxes, the budget and the totals.
func (m Model) shiftStrip() []string {
	s, b := m.snap, m.snap.Budget
	var slots []string
	working := 0
	for _, x := range s.Boxes {
		if !x.Working && !x.Paused {
			continue
		}
		working++
		st := cyan
		if x.Paused {
			st = yellow
		}
		slots = append(slots, st.Render("■ ")+persona(x.Persona, x.Stage)+dim.Render(" "+cut(strings.TrimPrefix(x.Item, s.Owner+"/"), 18)))
	}
	for range max(0, b.Cap-working) {
		slots = append(slots, faint.Render("□ free"))
	}
	boxes := dim.Render("boxes  ") + strings.Join(slots, dim.Render("  "))

	launch := b.Launch5h
	gate := green.Render("launching")
	if len(b.Gate) > 0 {
		gate = orange.Render("holding: " + cut(b.Gate[0], 50))
	}
	if len(b.Pause) > 0 {
		gate = red.Render("pausing: " + cut(b.Pause[0], 50))
	}
	limits := ""
	if launch > 0 {
		limits += yellow.Render(fmt.Sprintf("  ┊ launch %.0f%%", launch*100))
	}
	if b.Pause5h > 0 {
		limits += red.Render(fmt.Sprintf("  ┊ pause %.0f%%", b.Pause5h*100))
	}
	budget := dim.Render("5h     ") + meter(b.FiveHour, 30, launch, b.Pause5h) + " " + bold.Render(pct(b.FiveHour)) +
		limits + "   " + gate

	t := s.Shift
	stat := func(n int, label string, st lipgloss.Style) string {
		return st.Render(fmt.Sprint(n)) + dim.Render(" "+label)
	}
	since := ""
	if !t.Start.IsZero() {
		since = dim.Render(" since " + t.Start.Local().Format("15:04"))
	}
	lines := []string{boxes, budget}
	return append(lines, wrapJoin(dim.Render("shift  "), []string{
		stat(t.Merged, "merged", green.Bold(true)),
		stat(t.Launched, fmt.Sprintf("boxes (%d thrown away)", t.Archived), bold),
		stat(t.Moves, "moves, no person", bold),
		stat(t.Caught, "caught before merge", orange),
		stat(t.Operator, "operator stepped in", bold),
		stat(len(t.Handed), "handed to the operator", yellow) + since,
	}, dim.Render(" · "), m.width)...)
}

// wrapJoin joins parts with sep into lines of at most w cells, the first behind
// lead and the rest indented to match it.
func wrapJoin(lead string, parts []string, sep string, w int) []string {
	indent := strings.Repeat(" ", lipgloss.Width(lead))
	var lines []string
	cur := lead
	empty := true
	for _, p := range parts {
		switch {
		case empty:
			cur += p
		case lipgloss.Width(cur)+lipgloss.Width(sep)+lipgloss.Width(p) > w:
			lines = append(lines, cur)
			cur = indent + p
		default:
			cur += sep + p
		}
		empty = false
	}
	return append(lines, cur)
}

// meter is a gauge of width w filled to f, with a tick at the launch limit and one
// at the pause limit. The fill turns yellow at the launch limit and red at pause.
func meter(f *float64, w int, launch, pause float64) string {
	if f == nil {
		return dim.Render("▕" + strings.Repeat("·", w) + "▏")
	}
	v := min(max(*f, 0), 1)
	fill := int(v*float64(w) + 0.5)
	style := green
	switch {
	case pause > 0 && v >= pause:
		style = red
	case launch > 0 && v >= launch:
		style = yellow
	}
	tick := func(x float64) int {
		if x <= 0 {
			return -1
		}
		return min(int(x*float64(w)), w-1)
	}
	lt, pt := tick(launch), tick(pause)
	var sb strings.Builder
	sb.WriteString(dim.Render("▕"))
	for i := range w {
		switch {
		case i < fill:
			sb.WriteString(style.Render("█"))
		case i == pt:
			sb.WriteString(red.Render("┊"))
		case i == lt:
			sb.WriteString(yellow.Render("┊"))
		default:
			sb.WriteString(faint.Render("░"))
		}
	}
	sb.WriteString(dim.Render("▏"))
	return sb.String()
}

// logTail is the newest n log lines, as the Log panel draws them.
func (m Model) logTail(n int) []string { return m.logLines(n, 0) }
