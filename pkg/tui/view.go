package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ekristen/guppi/pkg/state"
)

// The palette. lipgloss downsamples it on terminals with fewer colors.
var (
	cText    = lipgloss.Color("#D0D0D0")
	cDim     = lipgloss.Color("#6C6C6C")
	cFaint   = lipgloss.Color("#3A3A3A")
	cAccent  = lipgloss.Color("#7D56F4")
	cWorking = lipgloss.Color("#5FD7FF")
	cWaiting = lipgloss.Color("#FFAF00")
	cStuck   = lipgloss.Color("#FF5F5F")
	cQueued  = lipgloss.Color("#87AFFF")
	cDone    = lipgloss.Color("#5FD787")
	cBack    = lipgloss.Color("#FF875F")

	bold     = lipgloss.NewStyle().Bold(true)
	dim      = lipgloss.NewStyle().Foreground(cDim)
	faint    = lipgloss.NewStyle().Foreground(cFaint)
	text     = lipgloss.NewStyle().Foreground(cText)
	red      = lipgloss.NewStyle().Foreground(cStuck).Bold(true)
	green    = lipgloss.NewStyle().Foreground(cDone)
	yellow   = lipgloss.NewStyle().Foreground(cWaiting)
	cyan     = lipgloss.NewStyle().Foreground(cWorking)
	blue     = lipgloss.NewStyle().Foreground(cQueued)
	orange   = lipgloss.NewStyle().Foreground(cBack)
	title    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(cAccent).Padding(0, 1)
	pill     = lipgloss.NewStyle().Bold(true).Padding(0, 1)
	section  = lipgloss.NewStyle().Bold(true).Foreground(cText)
	selBar   = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	tabOn    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(cAccent).Padding(0, 1)
	tabOff   = lipgloss.NewStyle().Foreground(cDim).Padding(0, 1)
	selected = lipgloss.NewStyle().Bold(true)
)

// stageColor gives each stage its own color, the same everywhere, whoever holds
// it: a persona is shown in the color of the stage it is working. The PM's
// statuses share the pm stage's.
var stageColor = map[string]lipgloss.Style{
	"pm":        lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD75F")),
	"research":  lipgloss.NewStyle().Foreground(lipgloss.Color("#5FD7D7")),
	"repro":     lipgloss.NewStyle().Foreground(lipgloss.Color("#D787FF")),
	"implement": lipgloss.NewStyle().Foreground(lipgloss.Color("#5FAFFF")),
	"review":    lipgloss.NewStyle().Foreground(lipgloss.Color("#FF8700")),
	"qa":        lipgloss.NewStyle().Foreground(lipgloss.Color("#D787FF")),
	"merge":     lipgloss.NewStyle().Foreground(lipgloss.Color("#87D787")),
}

// pmStatuses are the statuses the PM holds, colored as the pm stage.
var pmStatuses = []string{"triage", "idea", "requested", "drafted", "backlog"}

// persona is NAME in the color of STAGE (a stage, or a status without status/).
func persona(name, stage string) string {
	if name == "" {
		return ""
	}
	if slices.Contains(pmStatuses, stage) {
		stage = "pm"
	}
	if s, ok := stageColor[stage]; ok {
		return s.Render(name)
	}
	return text.Render(name)
}

// View renders the dashboard.
func (m Model) View() tea.View {
	v := tea.NewView(m.Render())
	v.AltScreen = true
	v.WindowTitle = "guppi"
	return v
}

// Render is the dashboard as a string (View's content; tests read it).
func (m Model) Render() string {
	lines := m.header()
	lines = append(lines, m.tabs(), "")
	body := m.body()
	h := m.bodyHeight()
	if len(body) > h {
		body = body[:h]
	}
	for len(body) < h {
		body = append(body, "")
	}
	lines = append(lines, body...)
	lines = append(lines, m.footerLine())
	for i, l := range lines {
		lines[i] = trunc(l, m.width)
	}
	return strings.Join(lines, "\n")
}

func trunc(s string, w int) string {
	if w <= 0 || lipgloss.Width(s) <= w {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(s)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// pad pads a styled string to w cells.
func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func pct(f *float64) string {
	if f == nil {
		return "?"
	}
	return fmt.Sprintf("%.0f%%", *f*100)
}

// gauge is a bar of width w filled to f, colored by how close it is to limit, with
// a tick at mark (0 for none).
func gauge(f *float64, w int, limit, mark float64) string {
	if f == nil {
		return dim.Render("▕" + strings.Repeat("·", w) + "▏")
	}
	v := min(max(*f, 0), 1)
	fill := int(v*float64(w) + 0.5)
	style := green
	switch {
	case limit > 0 && v >= limit:
		style = red
	case limit > 0 && v >= limit*0.8:
		style = yellow
	}
	tick := -1
	if mark > 0 {
		tick = min(int(mark*float64(w)), w-1)
	}
	var b strings.Builder
	b.WriteString(dim.Render("▕"))
	for i := range w {
		switch {
		case i < fill:
			b.WriteString(style.Render("█"))
		case i == tick:
			b.WriteString(yellow.Render("┊"))
		default:
			b.WriteString(faint.Render("░"))
		}
	}
	b.WriteString(dim.Render("▏"))
	return b.String()
}

func (m Model) header() []string {
	now := m.now()
	if m.snap == nil {
		msg := red.Render("● daemon not reachable") + dim.Render("  retrying; start it with `guppi watch`")
		if m.connected {
			msg = dim.Render("waiting for the first snapshot…")
		}
		return []string{title.Render("guppi"), msg}
	}
	s := m.snap
	mode := s.Policy.Mode
	modeStyle := map[string]lipgloss.Style{"on": green, "shadow": yellow, "off": dim}[mode]
	top := title.Render("guppi") + " " + bold.Render(s.Portfolio) + dim.Render(" · policy ") + modeStyle.Render(mode)
	if s.Policy.Paused {
		top += " " + pill.Foreground(lipgloss.Color("#000000")).Background(cStuck).Render("PAUSED")
	}
	right := ""
	if !m.connected {
		right = red.Render("● disconnected, retrying")
	} else {
		right = green.Render("●") + dim.Render(" live")
	}
	if !s.PassAt.IsZero() {
		right += dim.Render(" · pass " + ago(now, s.PassAt) + " ago")
	}
	right += dim.Render(" · " + s.Version)
	top = spread(top, right, m.width)

	b := s.Budget
	gate := green.Render("● open")
	if len(b.Gate) > 0 {
		gate = red.Render("● closed") + dim.Render(" "+cut(b.Gate[0], 40))
	}
	slots := ""
	for i := range max(b.Cap, b.Working) {
		if i < b.Working {
			slots += cyan.Render("■")
		} else {
			slots += faint.Render("□")
		}
	}
	launch := b.Launch5h
	if launch == 0 {
		launch = 0.8 // a daemon from before the snapshot carried its limits
	}
	budget := dim.Render("5h ") + meter(b.FiveHour, 12, launch, b.Pause5h) + " " + pct(b.FiveHour) +
		dim.Render("   7d ") + gauge(b.SevenDay, 12, b.PaceLine, b.PaceLine) + " " + pct(b.SevenDay) +
		dim.Render(fmt.Sprintf(" pace %.0f%%", b.PaceLine*100))
	if b.Stale || !b.Known {
		budget += yellow.Render(" (stale)")
	}
	budget += dim.Render("   gate ") + gate + dim.Render("   boxes ") + slots + dim.Render(fmt.Sprintf(" %d/%d", b.Working, b.Cap))
	if b.Window != "" {
		budget += dim.Render("   window ") + cyan.Render(b.Window)
	}
	lines := []string{top, budget}
	if len(b.Pause) > 0 {
		lines = append(lines, red.Render("▲ over the pause limit: ")+b.Pause[0])
	}
	if s.Error != "" {
		lines = append(lines, red.Render("▲ last pass failed: ")+s.Error)
	}
	lines = append(lines, m.attention())
	return lines
}

// spread puts left and right on one line of width w.
func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return left + "  " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// attention is the counts that say how the pipeline is doing.
func (m Model) attention() string {
	n := map[int]int{}
	for _, it := range m.snap.Items {
		n[group(it)]++
	}
	chip := func(g int, glyph, label string, st lipgloss.Style) string {
		if n[g] == 0 {
			return faint.Render(fmt.Sprintf("%s 0 %s", glyph, label))
		}
		return st.Render(fmt.Sprintf("%s %d %s", glyph, n[g], label))
	}
	return strings.Join([]string{
		chip(gWaiting, "◆", "waiting on you", yellow.Bold(true)),
		chip(gStuck, "!", "stuck", red),
		chip(gWorking, "●", "working", cyan),
		chip(gQueued, "◌", "queued", blue),
		chip(gOther, "○", "idle", dim),
	}, dim.Render("   "))
}

func (m Model) tabs() string {
	var parts []string
	for i, n := range panelNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		if i == Waiting && m.snap != nil {
			if w := len(m.snap.Waiting()); w > 0 {
				label += fmt.Sprintf(" (%d)", w)
			}
		}
		if i == m.panel {
			parts = append(parts, tabOn.Render(label))
		} else {
			parts = append(parts, tabOff.Render(label))
		}
	}
	return strings.Join(parts, " ")
}

func (m Model) body() []string {
	if m.snap == nil {
		return nil
	}
	if m.detail {
		if it, ok := m.selectedItem(); ok {
			return m.itemPage(it)
		}
	}
	switch m.panel {
	case Board:
		return m.board()
	case Waiting:
		return m.waiting()
	case Boxes:
		return m.boxes()
	case Shift:
		return m.shiftView()
	default:
		return m.log()
	}
}

// -- the pipeline track ---------------------------------------------------------

// track is the delivery pipeline's nodes; intake covers everything before the work.
var track = []string{"intake", "implement", "review", "qa", "merge"}

func node(stage string) string {
	switch stage {
	case "implement", "review", "qa", "merge":
		return stage
	case "done", "declined", "split":
		return "done"
	}
	return "intake"
}

// glyph is the current node's mark, from how the item stands.
func glyph(it state.Item) string {
	switch group(it) {
	case gWaiting:
		return yellow.Bold(true).Render("◆")
	case gStuck:
		return red.Render("!")
	case gWorking:
		return cyan.Bold(true).Render("●")
	case gQueued:
		return blue.Render("◌")
	}
	return text.Render("○")
}

// trackLine draws the item's pipeline: what it passed, where it is, what's left.
func trackLine(it state.Item) string {
	cur := node(stage(it))
	visited, back := map[string]bool{}, map[string]int{}
	for _, s := range it.History {
		n := node(s.Stage)
		visited[n] = true
		if s.Outcome == state.OutcomeBack {
			back[n]++
		}
	}
	curIdx := len(track)
	for i, n := range track {
		if n == cur {
			curIdx = i
		}
	}
	var parts []string
	for i, n := range track {
		label := n
		if n == "intake" && cur == "intake" && stage(it) != "" {
			label = stage(it)
		}
		var g, l string
		switch {
		case i == curIdx:
			g, l = glyph(it), bold.Render(label)
		case i < curIdx && back[n] > 0:
			g, l = orange.Render("↺"), text.Render(label)+orange.Render(fmt.Sprintf("×%d", back[n]+1))
		case i < curIdx && visited[n]:
			g, l = green.Render("✓"), text.Render(label)
		case i < curIdx:
			g, l = faint.Render("–"), faint.Render(label)
		default:
			g, l = faint.Render("·"), faint.Render(label)
		}
		parts = append(parts, g+" "+l)
		if i < len(track)-1 {
			if i < curIdx {
				parts = append(parts, green.Render("──"))
			} else {
				parts = append(parts, faint.Render("──"))
			}
		}
	}
	if cur == "done" {
		parts = append(parts, green.Render("── ✓ done"))
	}
	return strings.Join(parts, " ")
}

// -- the board ------------------------------------------------------------------

func (m Model) board() []string {
	items := m.boardItems()
	if len(items) == 0 {
		return []string{"", dim.Render("  nothing in flight")}
	}
	var lines []string
	sel := m.cursor[Board]
	selLine := 0
	curGroup := -1
	for i, it := range items {
		if g := group(it); g != curGroup {
			curGroup = g
			n := 0
			for _, x := range items {
				if group(x) == g {
					n++
				}
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, groupStyle[g].Render(groupNames[g])+dim.Render(fmt.Sprintf("  %d", n)))
		}
		if i == sel {
			selLine = len(lines)
		}
		lines = append(lines, m.itemRows(it, i == sel)...)
	}
	return window(lines, selLine, m.bodyHeight())
}

// itemRows is an item on the board: its title line, then its track and holder.
func (m Model) itemRows(it state.Item, sel bool) []string {
	now := m.now()
	bar := groupStyle[group(it)].Render("▎")
	lead, num, name := bar, dim.Render(fmt.Sprintf("#%-5d", it.Number)), text.Render(cut(it.Title, 60))
	if sel {
		lead, num, name = selBar.Render("▶"), selBar.Render(fmt.Sprintf("#%-5d", it.Number)), selected.Render(cut(it.Title, 60))
		bar = selBar.Render("▎")
	}
	since := ""
	if !it.StatusSince.IsZero() {
		since = dim.Render(ago(now, it.StatusSince) + " in " + stage(it))
	}
	first := spread(lead+" "+num+" "+name, since+" ", min(m.width, 120))

	var who []string
	if it.Persona != "" {
		h := persona(it.Persona, stage(it))
		if !it.BoxSince.IsZero() {
			h += dim.Render(" " + ago(now, it.BoxSince))
		}
		who = append(who, h)
	}
	if it.MaxRounds > 0 && it.Round > 0 {
		who = append(who, orange.Render(fmt.Sprintf("round %d/%d", it.Round, it.MaxRounds)))
	}
	note := ""
	switch {
	case it.Waiting != "":
		note = yellow.Render(cut(it.Waiting, 60))
	case it.Detail != "" && group(it) != gWorking:
		note = dim.Render(cut(it.Kind+": "+it.Detail, 60))
	}
	if note != "" {
		who = append(who, note)
	}
	second := "  " + bar + "       " + trackLine(it)
	if len(who) > 0 {
		second += dim.Render("   ") + strings.Join(who, dim.Render(" · "))
	}
	return []string{first, second}
}

// window keeps line sel in view.
func window(lines []string, sel, h int) []string {
	if len(lines) <= h {
		return lines
	}
	start := max(0, sel-h/3)
	if start+h > len(lines) {
		start = len(lines) - h
	}
	return lines[start : start+h]
}

// -- one item -------------------------------------------------------------------

var outcomeMark = map[string]string{
	state.OutcomePassed: green.Render("✓"),
	state.OutcomeBack:   orange.Render("↺"),
}

// itemPage is one item, full screen: where it stands, and its way so far.
func (m Model) itemPage(it state.Item) []string {
	now := m.now()
	out := []string{
		"  " + glyph(it) + " " + bold.Render(fmt.Sprintf("#%d %s", it.Number, it.Title)),
		"    " + dim.Render(it.Ref+" · "+it.URL),
		"",
		"    " + trackLine(it),
		"",
	}
	switch {
	case it.Waiting != "":
		out = append(out, "    "+yellow.Bold(true).Render("◆ waiting on you: ")+it.Waiting)
	case it.Detail != "":
		out = append(out, "    "+groupStyle[group(it)].Render(it.Kind)+dim.Render(": ")+it.Detail)
	}
	if it.Box != "" {
		out = append(out, "    "+persona(it.Persona, stage(it))+dim.Render(" in ")+it.Box+dim.Render(" since "+ago(now, it.BoxSince)+
			"   attach: ")+text.Render("discobox attach "+it.Box))
	}
	if it.MaxRounds > 0 {
		r := fmt.Sprintf("send-backs %d of %d", it.Round, it.MaxRounds)
		if it.Round > 0 {
			r = orange.Render(r)
		} else {
			r = dim.Render(r)
		}
		out = append(out, "    "+r)
	}
	out = append(out, "", "    "+section.Render("History"))
	if len(it.History) == 0 {
		return append(out, "    "+dim.Render("none yet (the daemon fills it in on its next pass)"))
	}
	out = append(out, "    "+dim.Render(fmt.Sprintf("  %-10s %-12s %-6s %-7s %-22s %s", "stage", "held by", "at", "took", "box", "verdict")))
	for _, s := range it.History {
		mark := outcomeMark[s.Outcome]
		if s.Outcome == state.OutcomeNow {
			mark = glyph(it)
		}
		end := s.End
		if end.IsZero() {
			end = now
		}
		took := dur(end.Sub(s.Start))
		if s.Outcome == state.OutcomeNow && node(s.Stage) == "done" {
			took = ""
		}
		holder := s.Persona
		if holder == "" {
			holder = "operator"
			if s.Stage == "done" || s.Stage == "declined" {
				holder = ""
			}
		}
		verdict := s.Verdict
		vs := text
		switch {
		case strings.Contains(verdict, "BLOCKING"), strings.Contains(verdict, "REFUTED"), strings.Contains(verdict, "NOT "):
			vs = orange
		case strings.Contains(verdict, "CLEAR"), strings.Contains(verdict, "VERIFIED"), strings.Contains(verdict, "merged"),
			strings.Contains(verdict, "Merged"), strings.Contains(verdict, "CONFIRMED"):
			vs = green
		}
		out = append(out, "    "+mark+" "+pad(bold.Render(s.Stage), 10)+" "+pad(persona(holder, s.Stage), 12)+" "+
			dim.Render(fmt.Sprintf("%-6s %-7s ", s.Start.Local().Format("15:04"), took))+
			pad(dim.Render(s.Box), 22)+" "+vs.Render(verdict))
	}
	return out
}

// dur is a short duration.
func dur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// -- the other panels -----------------------------------------------------------

func (m Model) waiting() []string {
	items := m.waitingItems()
	if len(items) == 0 {
		return []string{"", green.Render("  ✓ nothing waits on you")}
	}
	var lines []string
	selLine := 0
	for i, it := range items {
		if i == m.cursor[Waiting] {
			selLine = len(lines)
		}
		rows := m.itemRows(it, i == m.cursor[Waiting])
		lines = append(lines, rows...)
		lines = append(lines, "          "+dim.Render(it.URL), "")
	}
	return window(lines, selLine, m.bodyHeight())
}

func (m Model) boxes() []string {
	if len(m.snap.Boxes) == 0 {
		return []string{"", dim.Render("  no persona boxes")}
	}
	now := m.now()
	lines := []string{dim.Render(fmt.Sprintf("    %-11s %-22s %-14s %-22s %-14s %s", "persona", "box", "stage/event", "item", "agent", "age"))}
	for i, b := range m.snap.Boxes {
		what := b.Stage
		if b.Event != "" {
			what += "/" + b.Event
		}
		agent := b.Agent
		if agent == "" {
			agent = b.State
		}
		mark, as := faint.Render("○"), dim
		switch {
		case b.Paused:
			mark, as, agent = yellow.Render("‖"), yellow, agent+" (paused)"
		case b.Working:
			mark, as = cyan.Render("●"), cyan
		case agent == "blocked":
			mark, as = yellow.Render("◆"), yellow
		}
		cursor := "  "
		if i == m.cursor[Boxes] {
			cursor = selBar.Render("▶ ")
		}
		lines = append(lines, cursor+mark+" "+pad(persona(b.Persona, b.Stage), 11)+" "+pad(text.Render(b.ID), 22)+" "+
			pad(dim.Render(cut(what, 14)), 14)+" "+pad(text.Render(cut(b.Item, 22)), 22)+" "+pad(as.Render(agent), 14)+" "+
			dim.Render(ago(now, b.Created)))
	}
	return window(lines, m.cursor[Boxes]+1, m.bodyHeight())
}

var kindColor = map[string]lipgloss.Style{
	"moved": green, "launched": cyan, "working": cyan, "operator": yellow, "gate": blue, "held": blue, "ready": blue,
	"stale": red, "error": red, "closed": green,
}

func (m Model) log() []string { return m.logLines(m.bodyHeight(), m.logBack) }

// logLines is h log lines, ending back lines up from the newest.
func (m Model) logLines(h, back int) []string {
	ev := m.snap.Events
	if len(ev) == 0 {
		return []string{"", dim.Render("  no events yet")}
	}
	end := len(ev) - back
	start := max(0, end-h)
	var lines []string
	for _, e := range ev[start:end] {
		text := e.Text
		if text == "" {
			text = strings.TrimSpace(e.Ref + ": " + e.Kind + ": " + e.Detail)
		}
		if e.Ref != "" && strings.HasPrefix(text, e.Ref) {
			rest := strings.TrimPrefix(text, e.Ref)
			ks := kindColor[e.Kind]
			if e.Kind != "" && strings.HasPrefix(rest, ": "+e.Kind) {
				rest = ": " + ks.Render(e.Kind) + strings.TrimPrefix(rest, ": "+e.Kind)
			}
			text = bold.Render(e.Ref) + rest
		}
		lines = append(lines, dim.Render(e.At.Local().Format("15:04:05"))+"  "+text)
	}
	return lines
}

func (m Model) footerLine() string {
	if m.confirm != "" {
		return yellow.Bold(true).Render("? " + m.confirm + " the policy?  y / n")
	}
	k := func(key, what string) string { return text.Render(key) + dim.Render(" "+what) }
	keys := strings.Join([]string{k("tab", "panel"), k("j/k", "move"), k("enter", "item"), k("esc", "back"),
		k("p/r", "pause/resume"), k("q", "quit")}, dim.Render("  ·  "))
	if m.panel == Log && m.logBack > 0 {
		keys = yellow.Render(fmt.Sprintf("scrolled %d up (G: newest)  ", m.logBack)) + keys
	}
	if m.footer != "" {
		return text.Render(m.footer) + "   " + keys
	}
	return keys
}
