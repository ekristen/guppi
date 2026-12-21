package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/boxlog"
	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/policy"
)

// sameReset is how close (seconds) two resets are to name the same window.
const sameReset = 900

// headerReading is the utilization and reset of each window one response carried,
// or nil.
func (s *Service) headerReading(ctx context.Context, box, id string) map[string]WindowReading {
	rec, err := s.D.AuditGet(ctx, box, id)
	if err != nil {
		s.log(fmt.Sprintf("could not read %s: %v", id, err))
		return nil
	}
	out := map[string]WindowReading{}
	any := false
	for _, w := range windowNames {
		r := WindowReading{Util: num(header(rec, w+"-Utilization")), Reset: num(header(rec, w+"-Reset"))}
		if r.Util != nil {
			any = true
		}
		out[w] = r
	}
	if !any {
		return nil
	}
	return out
}

// BoxUsage is every Anthropic request one box made, summed, and split by model.
// The proxy keeps a box's requests after it is archived, until it is purged. With
// readings non-nil, each response's window readings are appended to it.
func (s *Service) BoxUsage(ctx context.Context, box string, readings *[]TimedReading) (Totals, map[string]Totals, error) {
	total, models := Totals{}, map[string]Totals{}
	xs, err := s.D.AuditHTTP(ctx, discobox.AuditQuery{Box: box, Host: Host, Limit: 5000})
	if err != nil {
		return total, models, err
	}
	for _, x := range xs {
		if !strings.Contains(x.URL, "/v1/messages") || x.Blocked {
			continue
		}
		if readings != nil && (x.Status == 200 || x.Status == 429) {
			if r := s.headerReading(ctx, box, x.ID); r != nil {
				*readings = append(*readings, TimedReading{At: unixOf(x.CreatedAt.Time), Windows: r})
			}
		}
		u := bodyUsage(s.D.AuditBody(ctx, box, x.ID))
		row := totalsOf(u)
		total.Add(row)
		m := models[modelOf(u)]
		m.Add(row)
		models[modelOf(u)] = m
	}
	return total, models, nil
}

type usageLine struct {
	Kind     string            `json:"kind"`
	ID       string            `json:"id"`
	At       string            `json:"at"`
	Total    Totals            `json:"total"`
	Models   map[string]Totals `json:"models"`
	Readings []TimedReading    `json:"readings"`
}

// Capture keeps a box's usage in the box log, once (force: again). Only a box
// discobox still lists, live or archived, is read: after a purge the proxy has
// nothing, and zeros would read as a free box.
func (s *Service) Capture(ctx context.Context, box string, force bool) error {
	if kept, err := boxlog.Usage(box); err != nil {
		return err
	} else if kept != nil && !force {
		s.log(box + " already captured")
		return nil
	}
	listed, err := s.D.List(ctx, true)
	if err != nil {
		return err
	}
	found := false
	for _, b := range listed {
		if b.ID == box {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%s is not listed (purged?); nothing to capture", box)
	}
	readings := []TimedReading{}
	total, models, err := s.BoxUsage(ctx, box, &readings)
	if err != nil {
		return err
	}
	if err := boxlog.Append(usageLine{Kind: "usage", ID: box, At: nowISO(), Total: total, Models: models,
		Readings: readings}); err != nil {
		return err
	}
	s.log(fmt.Sprintf("captured %s: %d requests, %s output", box, total.Requests, FmtK(float64(total.Output))))
	return nil
}

func parseISO(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, strings.Replace(s, "Z", "+00:00", 1))
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, s)
	}
	return t, err == nil
}

// runBoxes are the boxes tagged item=ITEM, plus any named in extra (ID or
// ID:stage), plus any the box log has for ITEM that discobox has since purged.
func (s *Service) runBoxes(ctx context.Context, item string, extra []string) ([]RunBox, error) {
	tagged, err := s.D.List(ctx, true, "item="+item)
	if err != nil {
		return nil, err
	}
	given := map[string]string{}
	for _, e := range extra {
		id, stage, _ := strings.Cut(e, ":")
		given[id] = stage
	}
	launches, err := boxlog.Launches()
	if err != nil {
		return nil, err
	}
	logged := map[string]boxlog.Entry{}
	for id, e := range launches {
		if e.Item == item {
			logged[id] = e
		}
	}
	want := map[string]bool{}
	for _, b := range tagged {
		want[b.ID] = true
	}
	for id := range given {
		want[id] = true
	}
	for id := range logged {
		want[id] = true
	}
	everyList, err := s.D.List(ctx, true)
	if err != nil {
		return nil, err
	}
	every := map[string]*discobox.Box{}
	for i := range everyList {
		every[everyList[i].ID] = &everyList[i]
	}
	created := func(id string) string {
		if b := every[id]; b != nil && !b.CreatedAt.IsZero() {
			return b.CreatedAt.Format(time.RFC3339)
		}
		return logged[id].At
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	key := func(id string) float64 {
		if t, ok := parseISO(created(id)); ok {
			return unixOf(t)
		}
		return 0
	}
	sort.Slice(ids, func(i, j int) bool {
		if ki, kj := key(ids[i]), key(ids[j]); ki != kj {
			return ki < kj
		}
		return ids[i] < ids[j]
	})
	out := make([]RunBox, 0, len(ids))
	for _, id := range ids {
		b, e := every[id], logged[id]
		tags := map[string]string{}
		name := ""
		if b != nil {
			tags, name = b.Tags, b.DisplayName
		}
		first := func(vs ...string) string {
			for _, v := range vs {
				if v != "" {
					return v
				}
			}
			return "?"
		}
		row := RunBox{ID: id, Persona: first(tags["persona"], e.Persona), Stage: first(tags["stage"], e.Stage, given[id]),
			Name: first(name), Models: map[string]Totals{}}
		if c := created(id); c != "" {
			row.Created = &c
		}
		row.Found = b != nil
		if !row.Found {
			if kept, err := boxlog.Usage(id); err == nil && kept != nil {
				row.Found = true
			}
		}
		out = append(out, row)
	}
	return out, nil
}

type point struct {
	at, u, reset float64
}

// windowCost is how far one window moved over a run. points are (time,
// utilization, reset) from the run's responses; before is the same from the newest
// response just before the run, or nil. A reset starts a new period; each period
// counts its highest reading less where it started: the reading before the run
// for the first period when it is the same window, else the first reading (which
// leaves out the first request's own share), and 0 for a period the run itself
// reset into.
func windowCost(points []point, before *point) *WindowCost {
	sorted := append([]point(nil), points...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.at != b.at {
			return a.at < b.at
		}
		if a.u != b.u {
			return a.u < b.u
		}
		return a.reset < b.reset
	})
	type period struct{ reset, first, top float64 }
	var periods []period
	for _, p := range sorted {
		if math.IsNaN(p.u) || math.IsNaN(p.reset) {
			continue
		}
		if n := len(periods); n > 0 && math.Abs(periods[n-1].reset-p.reset) <= sameReset {
			periods[n-1].top = math.Max(periods[n-1].top, p.u)
		} else {
			periods = append(periods, period{reset: p.reset, first: p.u, top: p.u})
		}
	}
	if len(periods) == 0 {
		return nil
	}
	p0 := periods[0]
	start, baseline := p0.first, "first"
	if before != nil && !math.IsNaN(before.u) && !math.IsNaN(before.reset) && before.reset != 0 &&
		math.Abs(before.reset-p0.reset) <= sameReset {
		start, baseline = before.u, "before"
	}
	delta := math.Max(0, p0.top-start)
	for _, p := range periods[1:] {
		delta += p.top
	}
	last := periods[len(periods)-1]
	return &WindowCost{From: start, To: last.top, Delta: round(delta, 4), Resets: len(periods) - 1,
		Baseline: baseline, ResetsAt: isoUnix(last.reset)}
}

func pointOf(at float64, w WindowReading) point {
	p := point{at: at, u: math.NaN(), reset: math.NaN()}
	if w.Util != nil {
		p.u = *w.Util
	}
	if w.Reset != nil {
		p.reset = *w.Reset
	}
	return p
}

func (w *Windows) cost(k string) *WindowCost {
	if k == "5h" {
		return w.FiveHour
	}
	return w.SevenDay
}

// WindowsSummary is one line on how far the run moved the windows, with what to
// read it with.
func WindowsSummary(w *Windows) string {
	if w == nil || (w.FiveHour == nil && w.SevenDay == nil) {
		return "Windows: no utilization reading in the run's responses."
	}
	var parts, notes []string
	first := false
	for _, k := range windowNames {
		c := w.cost(k)
		if c == nil {
			continue
		}
		reset := ""
		if c.Resets != 0 {
			reset = fmt.Sprintf(", %d reset", c.Resets)
		}
		parts = append(parts, fmt.Sprintf("%s +%s (%s→%s%s)", k, pct(c.Delta), pct(c.From), pct(c.To), reset))
		if c.Baseline == "first" {
			first = true
		}
	}
	if first {
		notes = append(notes, "counted from the run's first response, so its first request's share is left out")
	}
	if len(w.SharedWith) > 0 {
		notes = append(notes, fmt.Sprintf("includes %d other box(es) that made requests meanwhile", len(w.SharedWith)))
	} else if !w.OverlapKnown {
		notes = append(notes, "other boxes' requests meanwhile could not be checked")
	}
	notes = append(notes, "account-wide, whole percent; the subscription owner's own sessions aren't seen")
	note := strings.Join(notes, "; ")
	return "Windows: " + strings.Join(parts, ", ") + ". " + strings.ToUpper(note[:1]) + note[1:] + "."
}

// runWindows is how far the run moved the 5h and 7d windows, from the readings its
// responses carried, and whether any other box made requests while it ran (whose
// use the account-wide readings include).
func (s *Service) runWindows(ctx context.Context, readings []TimedReading, ids map[string]bool,
	cfg *policy.Usage) (Windows, error) {
	if len(readings) == 0 {
		return Windows{Summary: WindowsSummary(nil)}, nil
	}
	sort.SliceStable(readings, func(i, j int) bool { return readings[i].At < readings[j].At })
	start, end := readings[0].At, readings[len(readings)-1].At
	every, err := s.exchanges(ctx, "", 5000)
	if err != nil {
		return Windows{}, err
	}
	oldest, haveOldest := math.Inf(1), false
	sharedSet := map[string]bool{}
	for _, x := range every {
		at := unixOf(x.CreatedAt.Time)
		if at < oldest {
			oldest, haveOldest = at, true
		}
		if start <= at && at <= end && !ids[x.SandboxID] {
			sharedSet[x.SandboxID] = true
		}
	}
	shared := make([]string, 0, len(sharedSet))
	for id := range sharedSet {
		shared = append(shared, id)
	}
	sort.Strings(shared)
	// The newest reading before the run, if recent enough that little can have
	// used the window in between unseen.
	var beforeAt float64
	var before map[string]WindowReading
	fresh := staleMinutes(cfg) * 60
	for _, x := range every {
		at := unixOf(x.CreatedAt.Time)
		if at >= start || (x.Status != 200 && x.Status != 429) {
			continue
		}
		if at < start-fresh {
			break
		}
		if r := s.headerReading(ctx, x.SandboxID, x.ID); r != nil {
			beforeAt, before = at, r
			break
		}
	}
	w := Windows{Start: isoUnix(start), End: isoUnix(end), SharedWith: shared,
		OverlapKnown: haveOldest && oldest <= start}
	for _, k := range windowNames {
		pts := make([]point, 0, len(readings))
		for _, r := range readings {
			pts = append(pts, pointOf(r.At, r.Windows[k]))
		}
		var b *point
		if before != nil {
			p := pointOf(beforeAt, before[k])
			b = &p
		}
		c := windowCost(pts, b)
		if k == "5h" {
			w.FiveHour = c
		} else {
			w.SevenDay = c
		}
	}
	w.Summary = WindowsSummary(&w)
	return w, nil
}

// RunReport is one item's usage over every box that worked on it.
func (s *Service) RunReport(ctx context.Context, item string, extra []string, cfg *policy.Usage) (*RunReport, error) {
	boxes, err := s.runBoxes(ctx, item, extra)
	if err != nil {
		return nil, err
	}
	rep := &RunReport{Item: item, Boxes: []RunBox{}, ByStage: map[string]Totals{}, ByPersona: map[string]Totals{},
		ByModel: map[string]Totals{}}
	var readings []TimedReading
	ids := map[string]bool{}
	add := func(m map[string]Totals, k string, t Totals) {
		v := m[k]
		v.Add(t)
		m[k] = v
	}
	for _, b := range boxes {
		ids[b.ID] = true
		kept, err := boxlog.Usage(b.ID)
		if err != nil {
			return nil, err
		}
		var t Totals
		models := map[string]Totals{}
		if kept != nil { // captured on archive: final, and it outlives the purge
			if err := json.Unmarshal(kept.Total, &t); err != nil {
				return nil, fmt.Errorf("box log usage of %s: %w", b.ID, err)
			}
			if len(kept.Models) > 0 {
				if err := json.Unmarshal(kept.Models, &models); err != nil {
					return nil, fmt.Errorf("box log usage of %s: %w", b.ID, err)
				}
			}
			if len(kept.Readings) > 0 {
				var rs []TimedReading
				if err := json.Unmarshal(kept.Readings, &rs); err != nil {
					return nil, fmt.Errorf("box log readings of %s: %w", b.ID, err)
				}
				readings = append(readings, rs...)
			}
		} else {
			t, models, err = s.BoxUsage(ctx, b.ID, &readings)
			if err != nil {
				return nil, err
			}
		}
		b.Totals, b.Models = t, models
		rep.Boxes = append(rep.Boxes, b)
		rep.Total.Add(t)
		add(rep.ByStage, fmt.Sprintf("%s (%s)", b.Stage, b.Persona), t)
		add(rep.ByPersona, b.Persona, t)
		for m, mt := range models {
			add(rep.ByModel, m, mt)
		}
	}
	rep.RecordedAt = nowISO()
	w, err := s.runWindows(ctx, readings, ids, cfg)
	if err != nil {
		return nil, err
	}
	rep.Windows = w
	return rep, nil
}

// RunTable is the report as a table: one row per box, then the total.
func RunTable(rep *RunReport, markdown bool) string {
	head := []string{"box", "stage", "persona", "req", "input", "output", "cache rd", "cache wr"}
	row := func(a, b, c string, t Totals) []string {
		return []string{a, b, c, FmtK(float64(t.Requests)), FmtK(float64(t.Input)), FmtK(float64(t.Output)),
			FmtK(float64(t.CacheRead)), FmtK(float64(t.CacheWrite))}
	}
	rows := [][]string{}
	for _, b := range rep.Boxes {
		rows = append(rows, row(b.ID, b.Stage, b.Persona, b.Totals))
	}
	rows = append(rows, row("total", "", fmt.Sprintf("%d boxes", len(rep.Boxes)), rep.Total))
	var sb strings.Builder
	if markdown {
		sb.WriteString("| " + strings.Join(head, " | ") + " |\n")
		sb.WriteString("|" + strings.Repeat("---|", 3) + strings.Repeat("---:|", 5))
		for _, r := range rows {
			cells := make([]string, len(r))
			for i, c := range r {
				if strings.HasPrefix(c, "sbx_") {
					c = "`" + c + "`"
				}
				cells[i] = c
			}
			sb.WriteString("\n| " + strings.Join(cells, " | ") + " |")
		}
		return sb.String()
	}
	widths := []int{22, 11, 12, 6, 9, 9, 10, 10}
	all := append([][]string{head}, rows...)
	for n, r := range all {
		if n > 0 {
			sb.WriteString("\n")
		}
		for i, c := range r {
			if i < 3 {
				fmt.Fprintf(&sb, "%-*s", widths[i], c)
			} else {
				fmt.Fprintf(&sb, "%*s", widths[i], c)
			}
		}
	}
	return sb.String()
}

// ExchangeUsage is one response's usage and model.
func (s *Service) ExchangeUsage(ctx context.Context, box, id string) (Totals, string, error) {
	u := bodyUsage(s.D.AuditBody(ctx, box, id))
	return totalsOf(u), modelOf(u), nil
}
