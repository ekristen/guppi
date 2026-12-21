package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/usage"
)

// The digest runs at 07:00 and 14:00 local time. Each run covers the window that
// just closed: 07:00 covers 14:00 the day before to 07:00 (overnight), 14:00 covers
// 07:00 to 14:00 (day). Everything in it is read from the forge, so nothing is
// invented.

// Slots are the local hours the digest runs at.
var Slots = [2]int{7, 14}

var verdictRe = regexp.MustCompile(`^\*\*(Completion report|Review: |Verification: |Reproduction: |Authorized|` +
	`Auto-merged|Not auto-merged|Merged on approval|Scope|Plan|Fix needed|Research|Decision needed|Changes requested)`)

// mechanical are the moves the dispatcher makes from an artifact. Any other move as
// khan is Khan's call.
var mechanical = map[[2]string]bool{{"implement", "review"}: true, {"review", "qa"}: true,
	{"review", "implement"}: true, {"qa", "merge"}: true, {"qa", "implement"}: true, {"qa", "review"}: true,
	{"repro", "backlog"}: true, {"merge", "done"}: true, {"merge", "implement"}: true,
	{"qa", "decide"}: true, {"decide", "done"}: true} // the last two from before status/decide was renamed

var waitingLabels = []string{"status/idea", "status/drafted", "status/merge", "needs/decision"}

func slotTimes(day time.Time) []time.Time {
	var out []time.Time
	for _, h := range Slots {
		// The wall-clock hour, so a daylight-saving change doesn't move the slot.
		t := time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, day.Location())
		out = append(out, t, t.AddDate(0, 0, -1))
	}
	return out
}

// Window is the digest window ending at the last slot at or before now, from the
// slot before it. since and until (ISO times) override either end.
func Window(now time.Time, since, until string) (time.Time, time.Time, error) {
	now = now.Local()
	var end time.Time
	if until != "" {
		t, err := parseISO(until)
		if err != nil {
			return end, end, fmt.Errorf("--until: %w", err)
		}
		end = t
	} else {
		for _, t := range slotTimes(now) {
			if !t.After(now) && t.After(end) {
				end = t
			}
		}
	}
	var start time.Time
	if since != "" {
		t, err := parseISO(since)
		if err != nil {
			return start, end, fmt.Errorf("--since: %w", err)
		}
		start = t
	} else {
		for _, t := range slotTimes(end) {
			if t.Before(end) && t.After(start) {
				start = t
			}
		}
	}
	return start, end, nil
}

// parseISO reads an ISO time; one without a zone is local, as Python reads it.
func parseISO(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Local(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not an ISO time", s)
}

func shortRef(repo string, n int) string {
	if repo == "aws-nuke" {
		return fmt.Sprintf("#%d", n)
	}
	return fmt.Sprintf("%s#%d", repo, n)
}

func firstReason(body string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); l != "" {
			return trimRunes(l, 80)
		}
	}
	return "no reason given"
}

func trimRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func joinOr(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, "; ")
}

func countOf(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	n := map[string]int{}
	var order []string
	for _, x := range xs {
		if n[x] == 0 {
			order = append(order, x)
		}
		n[x]++
	}
	var out []string
	for _, x := range order {
		if n[x] > 1 {
			out = append(out, fmt.Sprintf("%s ×%d", x, n[x]))
		} else {
			out = append(out, x)
		}
	}
	return strings.Join(out, ", ")
}

// usageLines is the runs whose usage was recorded in the window, and output per
// stage over them.
func usageLines(start, end time.Time) []string {
	iso := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05") + "+00:00" }
	runs, err := usage.LedgerEntries(iso(start), iso(end))
	if err != nil {
		return []string{fmt.Sprintf("Not available: %s.", trim(err.Error(), 120))}
	}
	if len(runs) == 0 {
		return []string{"None."}
	}
	k := func(n int) string { return usage.FmtK(float64(n)) }
	var out []string
	stages := map[string]int{}
	var total usage.Totals
	for _, e := range runs {
		t := e.Total
		total.Requests += t.Requests
		total.Output += t.Output
		total.CacheRead += t.CacheRead
		for s, v := range e.ByStage {
			stages[s] += v.Output
		}
		ref := e.Item
		if _, rest, ok := strings.Cut(ref, "/"); ok {
			ref = strings.Replace(rest, "aws-nuke#", "#", 1)
		}
		var moved []string
		for _, w := range []struct {
			name string
			c    *usage.WindowCost
		}{{"5h", e.Windows.FiveHour}, {"7d", e.Windows.SevenDay}} {
			if w.c != nil {
				moved = append(moved, fmt.Sprintf("%s +%d%%", w.name, int(roundHalfEven(w.c.Delta*100))))
			}
		}
		m := strings.Join(moved, ", ")
		if m != "" && len(e.Windows.SharedWith) > 0 {
			m += " (shared)"
		}
		line := fmt.Sprintf("%s: %d boxes, %d req, %s output, %s cache read", ref, len(e.Boxes), t.Requests, k(t.Output), k(t.CacheRead))
		if m != "" {
			line += ", " + m
		}
		out = append(out, line)
	}
	type kv struct {
		k string
		v int
	}
	var st []kv
	for s, v := range stages {
		st = append(st, kv{s, v})
	}
	sort.SliceStable(st, func(i, j int) bool {
		if st[i].v != st[j].v {
			return st[i].v > st[j].v
		}
		return st[i].k < st[j].k
	})
	var stl []string
	for _, x := range st {
		stl = append(stl, x.k+" "+k(x.v))
	}
	return []string{
		fmt.Sprintf("Runs: %s.", strings.Join(out, "; ")),
		fmt.Sprintf("Total: %d req, %s output, %s cache read.", total.Requests, k(total.Output), k(total.CacheRead)),
		"Output by stage: " + strings.Join(stl, ", ") + ".",
	}
}

// roundHalfEven rounds as Python's round() does.
func roundHalfEven(x float64) float64 {
	t := float64(int64(x))
	diff := x - t
	switch {
	case diff > 0.5 || (diff == 0.5 && int64(t)%2 != 0):
		return t + 1
	case diff < -0.5 || (diff == -0.5 && int64(t)%2 != 0):
		return t - 1
	}
	return t
}

// Stuck is an item nothing will move.
type Stuck struct {
	Ref, Status, Why string
	At               time.Time
}

// Stalled is open items Khan was launched on for their current status (triage,
// backlog, requested, or research once Bill posted) and left there, with no claim
// and no needs/decision. The
// dispatcher won't launch him again until something moves, and he records a failed
// authorization check nowhere on the forge, so without this list nothing shows
// they are waiting.
func (d *Dispatcher) Stalled(ctx context.Context, repos []string) ([]Stuck, error) {
	var out []Stuck
	for _, repo := range repos {
		for _, lab := range []string{"status/triage", "status/backlog", "status/requested", "status/research"} {
			is, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{Labels: []string{lab}})
			if err != nil {
				return nil, err
			}
			for _, iss := range is {
				names := iss.LabelNames()
				if names[Claim] || names["needs/decision"] {
					continue
				}
				it, err := d.Load(ctx, repo, iss.Number)
				if err != nil {
					return nil, err
				}
				key := strings.TrimPrefix(lab, "status/")
				// Mulder's NOT REPRODUCED parks an item for the operator with only needs/repro on
				// it, and Khan is never launched on it: it counts too.
				waiting, err := it.waitingOnOperator()
				if err != nil {
					return nil, err
				}
				if waiting == "" {
					had, err := it.khanHad(key, "")
					if err != nil {
						return nil, err
					}
					if !had {
						continue // Khan hasn't had it yet: the loop launches him
					}
				}
				var needs []string
				for n := range names {
					if strings.HasPrefix(n, "needs/") {
						needs = append(needs, n)
					}
				}
				sort.Strings(needs)
				why := waiting
				if why == "" {
					why = "no needs/ label"
					if len(needs) > 0 {
						why = strings.Join(needs, ", ")
					}
				}
				boxes, err := it.Boxes()
				if err != nil {
					return nil, err
				}
				var last time.Time
				for _, b := range boxes {
					if b.Persona == d.Who.PM && b.Event == key && b.At.After(last) {
						last = b.At
					}
				}
				out = append(out, Stuck{shortRef(repo, iss.Number), key, why, last})
			}
		}
	}
	return out, nil
}

// digestData is what one window held.
type digestData struct {
	authorized, merged, sent, handed, odd, launched, records []string
	mech                                                     [][2]string // ref, step
	calls                                                    []call
	filed                                                    []Filed // with Source holding the title
	source                                                   map[[2]string]string
}

type call struct {
	at   time.Time
	ref  string
	what string
}

// Digest is what the pipeline did in the window, mechanical and Khan's. Unless dry,
// it is posted on the week's `Digest YYYY-Www` issue in the portfolio's inbox, once per window.
//
//nolint:gocyclo,funlen // the digest's sections, as the Python had them
func (d *Dispatcher) Digest(ctx context.Context, dry bool, since, until string) (string, error) {
	start, end, err := Window(time.Now(), since, until)
	if err != nil {
		return "", err
	}
	inw := func(t time.Time) bool { return !t.Before(start) && t.Before(end) }
	repos, err := d.Repos(ctx)
	if err != nil {
		return "", err
	}
	pol, err := policy.Load()
	if err != nil {
		return "", err
	}
	rounds := pol.MaxRounds()
	g := digestData{source: map[[2]string]string{}}
	possessive := regexp.MustCompile(`(\w+)'s`)
	sourceOf := func(src string) string {
		var names []string
		for _, m := range possessive.FindAllStringSubmatch(src, -1) {
			names = append(names, m[1])
		}
		if len(names) == 0 {
			return "?"
		}
		return strings.Join(names, ", ")
	}
	for _, repo := range repos {
		touched, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{State: "all", Since: start})
		if err != nil {
			return "", err
		}
		prs, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{State: "all", Pulls: true, Since: start})
		if err != nil {
			return "", err
		}
		prIssue := map[int]int{}
		linkRe := regexp.MustCompile(`(?m)^(?:Closes|Part of) ` + regexp.QuoteMeta(d.P.Owner+"/"+repo) + `#(\d+)\b`)
		for _, p := range prs {
			if m := linkRe.FindStringSubmatch(p.Body); m != nil {
				prIssue[p.Number], _ = strconv.Atoi(m[1])
			}
		}
		for _, iss := range touched {
			n := iss.Number
			sr := shortRef(repo, n)
			if iss.User.Login == d.Who.PM && inw(iss.CreatedAt) {
				g.filed = append(g.filed, Filed{Repo: repo, N: n, Source: trimRunes(iss.Title, 60)})
			}
			tl, err := d.F.Timeline(ctx, d.P.Owner, repo, n)
			if err != nil {
				return "", err
			}
			cs, err := d.F.Comments(ctx, d.P.Owner, repo, n)
			if err != nil {
				return "", err
			}
			cur, sendbacks := "", 0
			for _, e := range tl {
				if e.Type != "label" || e.Body != "1" || e.Label == nil {
					continue
				}
				name := e.Label.Name
				if name == "needs/decision" && inw(e.CreatedAt) {
					g.handed = append(g.handed, fmt.Sprintf("%s — needs/decision by %s", sr, e.User.Login))
				}
				if !strings.HasPrefix(name, "status/") {
					continue
				}
				to := strings.TrimPrefix(name, "status/")
				frm := cur
				cur = to
				if sendBackMoves[[2]string{frm, to}] {
					sendbacks++
					if inw(e.CreatedAt) {
						g.sent = append(g.sent, fmt.Sprintf("%s — %s→%s, round %d of %d", sr, frm, to, sendbacks, rounds))
					}
				}
				if !inw(e.CreatedAt) {
					continue
				}
				who := e.User.Login
				from := frm
				if from == "" {
					from = "∅"
				}
				step := from + "→" + to
				switch {
				case d.Who.Writer(who) && mechanical[[2]string{frm, to}]:
					g.mech = append(g.mech, [2]string{sr, step})
				case who == d.Who.PM && frm == "" && iss.User.Login == d.Who.PM:
					// the label he filed it with
				default:
					what := step
					switch {
					case !d.Who.Writer(who):
						what = step + " by " + who
					case who == d.Who.Guppi:
						if by := commandBy(d.Who.Guppi, cs, e.CreatedAt); by != "" {
							what = step + " by " + by
						}
					}
					g.calls = append(g.calls, call{e.CreatedAt, sr, what})
				}
			}
			names := iss.LabelNames()
			for _, c := range cs {
				if !inw(c.CreatedAt) {
					continue
				}
				who, fl := c.User.Login, forgeapi.FirstLine(c.Body)
				m := verdictRe.FindStringSubmatch(fl)
				switch {
				case m != nil && !d.Who.Owns(m[1], who):
					g.odd = append(g.odd, fmt.Sprintf("%s `%s` from %s", sr, trimRunes(fl, 50), who))
				case who == d.Who.Merge && strings.HasPrefix(fl, "**Auto-merged"):
					g.merged = append(g.merged, sr)
				case who == d.Who.Merge && strings.HasPrefix(fl, "**Not auto-merged") && names["status/merge"]: // still the operator's
					g.handed = append(g.handed, fmt.Sprintf("%s — not auto-merged: %s", sr, firstReason(c.Body)))
				case who != d.Who.PM || strings.HasPrefix(fl, usageHead):
					// a usage record is the dispatcher's, and goes in its own section
				case strings.HasPrefix(fl, "**Authorized"):
					g.authorized = append(g.authorized, sr)
					g.calls = append(g.calls, call{c.CreatedAt, sr, "Authorized"})
				case strings.HasPrefix(fl, "`claimed` by the dispatcher"):
					// from before claims moved to box tags; launches are read from those
				case strings.HasPrefix(fl, "Filed "):
					for _, f := range ParseFiled(d.P.Owner, fl) {
						g.source[[2]string{f.Repo, strconv.Itoa(f.N)}] = sr + ", " + sourceOf(f.Source)
					}
				case strings.HasPrefix(fl, "**"):
					what, _, _ := strings.Cut(fl, " — ")
					g.calls = append(g.calls, call{c.CreatedAt, sr, strings.Trim(strings.TrimSpace(what), "*")})
				default:
					g.calls = append(g.calls, call{c.CreatedAt, sr, fmt.Sprintf("comment “%s”", trimRunes(fl, 50))})
				}
			}
		}
		for _, p := range prs {
			cs, err := d.F.Comments(ctx, d.P.Owner, repo, p.Number)
			if err != nil {
				return "", err
			}
			for _, c := range cs {
				if !inw(c.CreatedAt) {
					continue
				}
				who, fl := c.User.Login, forgeapi.FirstLine(c.Body)
				m := verdictRe.FindStringSubmatch(fl)
				switch {
				case m != nil && !d.Who.Owns(m[1], who):
					g.odd = append(g.odd, fmt.Sprintf("PR %s `%s` from %s", shortRef(repo, p.Number), trimRunes(fl, 50), who))
				case who == d.Who.PM && strings.HasPrefix(fl, "Filed "):
					for _, f := range ParseFiled(d.P.Owner, fl) {
						g.source[[2]string{f.Repo, strconv.Itoa(f.N)}] = "PR " + shortRef(repo, p.Number) + ", " + sourceOf(f.Source)
					}
				case who == d.Who.PM && strings.HasPrefix(fl, "**Fix needed"):
					ref := fmt.Sprintf("PR %d", p.Number)
					if i := prIssue[p.Number]; i != 0 {
						ref = shortRef(repo, i)
					}
					g.calls = append(g.calls, call{c.CreatedAt, ref, fmt.Sprintf("Fix needed on PR %d", p.Number)})
				}
			}
		}
	}

	// Boxes launched in the window, from their tags (persona, item, stage, event).
	boxes, err := d.BoxesTagged(ctx, "persona", "item")
	if err != nil {
		return "", err
	}
	for _, b := range boxes {
		if b.At.IsZero() || !inw(b.At) || !strings.HasPrefix(b.Item, d.P.Owner+"/") {
			continue
		}
		rest := strings.TrimPrefix(b.Item, d.P.Owner+"/")
		r, ns, _ := strings.Cut(rest, "#")
		n, _ := strconv.Atoi(ns)
		what := b.Event
		if what == "" {
			what = b.Stage
		}
		s := b.Persona + " " + shortRef(r, n)
		if what != "" {
			s += " (" + what + ")"
		}
		g.launched = append(g.launched, s)
	}
	inbox, err := d.F.Issues(ctx, d.P.Owner, d.P.Inbox, forgeapi.IssueQuery{State: "all", Since: start})
	if err != nil {
		return "", err
	}
	for _, i := range inbox {
		if strings.HasPrefix(i.Title, recordHead) && inw(i.CreatedAt) {
			g.records = append(g.records, shortRef(d.P.Inbox, i.Number)+" "+strings.TrimPrefix(i.Title, recordHead))
		}
	}

	var waiting, claimedNow []string
	for _, repo := range repos {
		seen := map[int]map[string]bool{}
		var order []int
		for _, lab := range append(append([]string{}, waitingLabels...), Claim) {
			is, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{Labels: []string{lab}})
			if err != nil {
				return "", err
			}
			for _, iss := range is {
				names := iss.LabelNames()
				switch {
				case lab == Claim:
					var sts []string
					for n := range names {
						if strings.HasPrefix(n, "status/") {
							sts = append(sts, n)
						}
					}
					sort.Strings(sts)
					claimedNow = append(claimedNow, fmt.Sprintf("%s (%s)", shortRef(repo, iss.Number), strings.Join(sts, ", ")))
				case lab == "status/merge" && names["auto/authorized"] && !names["needs/decision"]:
					// the merge gate's
				default:
					if seen[iss.Number] == nil {
						seen[iss.Number] = map[string]bool{}
						order = append(order, iss.Number)
					}
					seen[iss.Number][lab] = true
				}
			}
		}
		sort.Ints(order)
		for _, n := range order {
			var ls []string
			for l := range seen[n] {
				ls = append(ls, l)
			}
			sort.Strings(ls)
			waiting = append(waiting, fmt.Sprintf("%s (%s)", shortRef(repo, n), strings.Join(ls, ", ")))
		}
	}

	usageL := usageLines(start, end)
	stuck, err := d.Stalled(ctx, repos)
	if err != nil {
		return "", err
	}
	var stuckL []string
	for _, s := range stuck {
		if !s.At.IsZero() {
			stuckL = append(stuckL, fmt.Sprintf("%s (%s, %s %s; %s)", s.Ref, s.Status, d.Who.PMName(), s.At.Local().Format("01-02 15:04"), s.Why))
		} else {
			stuckL = append(stuckL, fmt.Sprintf("%s (%s; %s)", s.Ref, s.Status, s.Why))
		}
	}
	label := "window"
	switch end.Hour() {
	case Slots[0]:
		label = "overnight"
	case Slots[1]:
		label = "day"
	}
	var byItem, acts []string
	mechBy := map[string][]string{}
	var mechOrder []string
	for _, m := range g.mech {
		if _, ok := mechBy[m[0]]; !ok {
			mechOrder = append(mechOrder, m[0])
		}
		mechBy[m[0]] = append(mechBy[m[0]], m[1])
	}
	for _, r := range mechOrder {
		byItem = append(byItem, r+" "+strings.Join(mechBy[r], ", "))
	}
	sort.SliceStable(g.calls, func(i, j int) bool {
		a, b := g.calls[i], g.calls[j]
		if !a.at.Equal(b.at) {
			return a.at.Before(b.at)
		}
		if a.ref != b.ref {
			return a.ref < b.ref
		}
		return a.what < b.what
	})
	actBy := map[string][]string{}
	var actOrder []string
	for _, c := range g.calls {
		if _, ok := actBy[c.ref]; !ok {
			actOrder = append(actOrder, c.ref)
		}
		actBy[c.ref] = append(actBy[c.ref], c.what)
	}
	for _, r := range actOrder {
		acts = append(acts, r+" "+strings.Join(actBy[r], ", "))
	}
	var filed []string
	for _, f := range g.filed {
		src := g.source[[2]string{f.Repo, strconv.Itoa(f.N)}]
		if src == "" {
			src = "?"
		}
		filed = append(filed, fmt.Sprintf("%s from %s: %s", shortRef(f.Repo, f.N), src, f.Source))
	}
	paused := ""
	if pol.Paused {
		paused = ", paused"
	}
	tz := end.Format("MST")
	body := strings.Join(append([]string{
		fmt.Sprintf("**Digest** — %s (%s: %s→%s %s, policy %s: %s%s)", end.Format("2006-01-02 15:04"), label,
			start.Format("01-02 15:04"), end.Format("15:04"), tz, d.P.Name, pol.ModeString(), paused),
		"",
		fmt.Sprintf("Authorized: %s.", joinOr(g.authorized)),
		fmt.Sprintf("Auto-merged: %s.", joinOr(g.merged)),
		fmt.Sprintf("Sent back: %s.", joinOr(g.sent)),
		fmt.Sprintf("Handed to the operator: %s.", joinOr(g.handed)),
		fmt.Sprintf("Waiting on the operator: %s.", joinOr(waiting)),
		fmt.Sprintf("Stalled (in triage, backlog, requested or research, nothing will move it): %s.", joinOr(stuckL)),
		fmt.Sprintf("Refused or odd: %s.", joinOr(g.odd)),
		"",
		fmt.Sprintf("**Dispatcher** (mechanical, %s)", Sign),
		fmt.Sprintf("Moves: %s.", joinOr(byItem)),
		fmt.Sprintf("Boxes launched: %s.", countOf(g.launched)),
		fmt.Sprintf("Claimed now: %s.", joinOr(claimedNow)),
		"",
		fmt.Sprintf("**%s** (judgment)", d.Who.PMNameStart()),
		fmt.Sprintf("Acts: %s.", joinOr(acts)),
		fmt.Sprintf("Filed: %s.", joinOr(filed)),
		"",
		"**Usage** (runs recorded this window, from the ledger)",
	}, append(usageL, fmt.Sprintf("Run records: %s.", joinOr(g.records)))...), "\n") + "\n"
	fmt.Fprint(d.out(), body)
	if dry {
		return body, nil
	}
	return body, d.postDigest(ctx, end, body)
}

func (d *Dispatcher) postDigest(ctx context.Context, end time.Time, body string) error {
	year, week := end.ISOWeek()
	title := fmt.Sprintf("Digest %d-W%02d", year, week)
	found, err := d.F.Issues(ctx, d.P.Owner, d.P.Inbox, forgeapi.IssueQuery{Text: title})
	if err != nil {
		return err
	}
	num := 0
	for _, i := range found {
		if i.Title == title && d.Who.Writer(i.User.Login) {
			num = i.Number
			break
		}
	}
	if num == 0 {
		iss, err := d.F.CreateIssue(ctx, d.P.Owner, d.P.Inbox, title, fmt.Sprintf(
			"Digests for %s, one comment per run (07:00 and 14:00), by guppi digest.", title[7:]), d.Who.Guppi)
		if err != nil {
			return err
		}
		num = iss.Number
		fmt.Fprintf(d.out(), "  created %s/%s#%d %s\n", d.P.Owner, d.P.Inbox, num, title)
	}
	head := strings.SplitN(body, "\n", 2)[0]
	cs, err := d.F.Comments(ctx, d.P.Owner, d.P.Inbox, num)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if forgeapi.FirstLine(c.Body) == head {
			fmt.Fprintf(d.out(), "  %s/%s#%d already has this window's digest; not posting again\n", d.P.Owner, d.P.Inbox, num)
			return nil
		}
	}
	c, err := d.F.Comment(ctx, d.P.Owner, d.P.Inbox, num, body, d.Who.Guppi)
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out(), "  posted %s\n", c.HTMLURL)
	return nil
}

// commandBy is who a label move guppi made at AT was the command of: the approver
// and the command its **Command** comment, posted just after the move, names
// ("alice's `build`"); "" when no such comment follows it.
func commandBy(guppi string, cs []forgeapi.Comment, at time.Time) string {
	for _, c := range cs {
		d := c.CreatedAt.Sub(at)
		if c.User.Login != guppi || d < -5*time.Second || d > 2*time.Minute ||
			!strings.HasPrefix(forgeapi.FirstLine(c.Body), commandHead) {
			continue
		}
		if m := commandByRe.FindStringSubmatch(c.Body); m != nil {
			return m[1] + " (`" + m[2] + "`)"
		}
	}
	return ""
}

var commandByRe = regexp.MustCompile("(?m)^(\\S+)'s `([a-z]+)` \\(c\\d+\\)")
