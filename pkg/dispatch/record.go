package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/usage"
)

const (
	usageHead  = "**Usage** — "
	recordHead = "Run record: "
)

// RunRecord is the lab/ops issue holding ITEM's run record, or nil.
func (d *Dispatcher) RunRecord(ctx context.Context, ref string) (*forgeapi.Issue, error) {
	title := recordHead + ref
	is, err := d.F.Issues(ctx, d.P.Owner, d.P.Inbox, forgeapi.IssueQuery{State: "all", Text: title})
	if err != nil {
		return nil, err
	}
	for i := range is {
		if is[i].Title == title && d.Who.Writer(is[i].User.Login) {
			return &is[i], nil
		}
	}
	return nil, nil
}

// Filed is one issue Khan filed, and what it came from.
type Filed struct {
	Repo   string
	N      int
	Source string
}

var (
	filedSplitRe = regexp.MustCompile(`(?:,\s*(?:and\s+)?|\s+and\s+)`)
	filedPartRe  = regexp.MustCompile(`^([\w.-]+)/([\w.-]+)#(\d+)(?:\s+from\s+(.+))?$`)
)

// ParseFiled reads Khan's `Filed …` line. It comes in three shapes: "Filed A from
// X.", "Filed A and B from X." (a shared source) and "Filed A from X, B from Y, and
// C from Z." A reference with no source of its own takes the next one's. Only
// references into OWNER count.
func ParseFiled(owner, line string) []Filed {
	if !strings.HasPrefix(line, "Filed ") {
		return nil
	}
	rest := strings.TrimRight(line[len("Filed "):], ". ")
	// Split only where the next part starts with owner/ (Python's lookahead).
	var parts []string
	for {
		locs := filedSplitRe.FindAllStringIndex(rest, -1)
		cut := -1
		var sepEnd int
		for _, l := range locs {
			if strings.HasPrefix(rest[l[1]:], owner+"/") {
				cut, sepEnd = l[0], l[1]
				break
			}
		}
		if cut < 0 {
			parts = append(parts, rest)
			break
		}
		parts = append(parts, rest[:cut])
		rest = rest[sepEnd:]
	}
	var out, pending []Filed
	for _, p := range parts {
		m := filedPartRe.FindStringSubmatch(strings.TrimSpace(p))
		if m == nil || m[1] != owner {
			continue
		}
		n, _ := strconv.Atoi(m[3])
		pending = append(pending, Filed{Repo: m[2], N: n})
		if m[4] != "" {
			for _, f := range pending {
				f.Source = strings.TrimSpace(m[4])
				out = append(out, f)
			}
			pending = nil
		}
	}
	return append(out, pending...)
}

// filedFrom is the issues Khan filed from this item's artifacts, by his `Filed …`
// comments.
func (it *Item) filedFrom() ([]string, error) {
	prs, err := it.PRs()
	if err != nil {
		return nil, err
	}
	idx := []int{it.N}
	for _, p := range prs {
		idx = append(idx, p.Number)
	}
	var out []string
	for _, n := range idx {
		cs, err := it.Comments(n)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			if c.User.Login != it.d.Who.PM {
				continue
			}
			for _, f := range ParseFiled(it.d.P.Owner, forgeapi.FirstLine(c.Body)) {
				s := fmt.Sprintf("%s/%s#%d", it.d.P.Owner, f.Repo, f.N)
				if f.Source != "" {
					s += " (from " + f.Source + ")"
				}
				out = append(out, s)
			}
		}
	}
	return out, nil
}

// recordUsageQuiet is the end of a run, as plan makes it: a usage failure is said,
// not raised.
func (d *Dispatcher) recordUsageQuiet(it *Item, dry bool) error {
	_, err := d.RecordUsage(it, dry, nil, false)
	return err
}

// RecordUsage adds up the run's usage over its boxes, appends it to the ledger, and
// writes the run record: a closed `Run record: ITEM` issue in lab/ops with the
// boxes, the usage and the bugs filed. Its body names the item, so the item's
// timeline shows a reference to it for whoever can read lab/ops; nothing is posted
// on the item. The proxy forgets a box's requests when the box is purged, so this is
// taken when the run ends. It returns 1 when the usage could not be read.
//
//nolint:funlen // one record, top to bottom
func (d *Dispatcher) RecordUsage(it *Item, dry bool, extraBoxes []string, force bool) (int, error) {
	cs, err := it.Comments(it.N)
	if err != nil {
		return 0, err
	}
	for _, c := range cs {
		if d.Who.Writer(c.User.Login) && forgeapi.FirstLine(c.Body) == usageHead+it.Ref {
			it.sayf("  usage already posted on %s, from before run records", it.Ref)
			return 0, nil
		}
	}
	rec, err := d.RunRecord(it.ctx, it.Ref)
	if err != nil {
		return 0, err
	}
	if rec != nil && !force && !isNotes(rec) {
		it.sayf("  run record already written: %s/%s#%d", d.P.Owner, d.P.Inbox, rec.Number)
		return 0, nil
	}
	tagged, err := it.Boxes()
	if err != nil {
		return 0, err
	}
	// Boxes from before ITEM tagging are named in old claim comments, with their stage.
	legacy, err := it.LegacyClaims()
	if err != nil {
		return 0, err
	}
	var extra []string
	for _, l := range legacy {
		if strings.HasPrefix(l.Status, "status/") {
			extra = append(extra, l.Box+":"+strings.TrimPrefix(l.Status, "status/"))
		}
	}
	extra = append(extra, extraBoxes...)
	cfg, err := policy.LoadUsage()
	if err != nil {
		return 0, err
	}
	rep, err := d.U.RunReport(it.ctx, it.Ref, extra, cfg)
	if err != nil {
		it.sayf("  (usage not recorded: %s)", trim(err.Error(), 200))
		return 1, nil
	}
	if len(rep.Boxes) == 0 {
		it.sayf("  (usage not recorded: no box is tagged item=%s)", it.Ref)
		return 1, nil
	}
	if !dry && rec == nil { // the ledger gets each run once
		if err := usage.AppendLedger(rep); err != nil {
			return 0, err
		}
	}
	t := rep.Total
	local := func(at time.Time) string {
		if at.IsZero() {
			return "?"
		}
		return at.Local().Format("01-02 15:04")
	}
	state := it.Status
	if state == "" {
		state = "unplaced"
	}
	lines := []string{
		fmt.Sprintf("Run record for %s: %s", it.Ref, it.Issue.Title), "",
		fmt.Sprintf("Ended %s, issue %s. Recorded by %s (`guppi`). Not a decision.", state, it.Issue.State, Sign), "",
		"**Boxes**", "",
		"| started | persona | stage | event | box |",
		"|---|---|---|---|---|",
	}
	for _, b := range tagged {
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | `%s` |", local(b.At), b.Persona, b.Stage, b.Event, b.ID))
	}
	summary := rep.Windows.Summary
	if summary == "" {
		summary = "Windows: not recorded."
	}
	k := func(n int) string { return usage.FmtK(float64(n)) }
	lines = append(lines, "", "**Usage**", "",
		fmt.Sprintf("%d boxes, %d requests: %s input, %s output, %s cache read, %s cache write tokens.",
			len(rep.Boxes), t.Requests, k(t.Input), k(t.Output), k(t.CacheRead), k(t.CacheWrite)), "",
		summary, "",
		"| stage | persona | box | model | req | output | cache rd | cache wr |",
		"|---|---|---|---|---:|---:|---:|---:|")
	for _, b := range rep.Boxes {
		main, top := "?", -1
		for m, mt := range b.Models {
			if mt.Output > top || (mt.Output == top && m < main) {
				main, top = m, mt.Output
			}
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | `%s` | %s | %d | %s | %s | %s |", b.Stage, b.Persona, b.ID, main,
			b.Requests, k(b.Output), k(b.CacheRead), k(b.CacheWrite)))
	}
	filed, err := it.filedFrom()
	if err != nil {
		return 0, err
	}
	fs := "none"
	if len(filed) > 0 {
		fs = strings.Join(filed, "; ")
	}
	lines = append(lines, "", "From the discobox proxy's record of each box's Anthropic requests (`guppi usage run`).", "",
		fmt.Sprintf("**Filed from this run**: %s.", fs))
	decided, err := it.decisions()
	if err != nil {
		return 0, err
	}
	if len(decided) > 0 {
		lines = append(lines, "", "**Decisions**", "")
		for _, l := range decided {
			lines = append(lines, "- "+l)
		}
	}
	body := strings.Join(lines, "\n") + "\n"
	if dry {
		it.sayf("%s", body)
		return 0, nil
	}
	if rec != nil {
		// The item's private notes become its run record: the comments stay under it.
		edit := forgeapi.IssueEdit{Body: &body}
		if rec.State != "closed" {
			closed := "closed"
			edit.State = &closed
		}
		if err := d.F.EditIssue(it.ctx, d.P.Owner, d.P.Inbox, rec.Number, edit); err != nil {
			return 0, err
		}
		it.sayf("  run record written over its notes: %s/%s#%d", d.P.Owner, d.P.Inbox, rec.Number)
		return 0, nil
	}
	created, err := d.F.CreateIssue(it.ctx, d.P.Owner, d.P.Inbox, recordHead+it.Ref, body, d.Who.Guppi)
	if err != nil {
		return 0, err
	}
	// A record, not work.
	closed := "closed"
	if err := d.F.EditIssue(it.ctx, d.P.Owner, d.P.Inbox, created.Number, forgeapi.IssueEdit{State: &closed}); err != nil {
		return 0, err
	}
	it.sayf("  run record %s/%s#%d", d.P.Owner, d.P.Inbox, created.Number)
	return 0, nil
}

// decisions are the item's decisions a person made, which approver made each, in
// order: a status an approver set (or guppi set on an approver's command), and a
// merge on an approver's approval.
func (it *Item) decisions() ([]string, error) {
	tl, err := it.d.F.Timeline(it.ctx, it.d.P.Owner, it.Repo, it.N)
	if err != nil {
		return nil, err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return nil, err
	}
	local := func(at time.Time) string { return at.Local().Format("01-02 15:04") }
	var out []string
	for _, e := range tl {
		if e.Type != "label" || e.Body != "1" || e.Label == nil || !strings.HasPrefix(e.Label.Name, "status/") &&
			e.Label.Name != "needs/decision" {
			continue
		}
		by := ""
		if ok, err := it.d.isApprover(e.User.Login); err != nil {
			return nil, err
		} else if ok {
			by = e.User.Login
		} else if e.User.Login == it.d.Who.Guppi {
			by = commandBy(it.d.Who.Guppi, cs, e.CreatedAt)
		}
		if by != "" {
			out = append(out, fmt.Sprintf("%s %s by %s", local(e.CreatedAt), e.Label.Name, by))
		}
	}
	for _, c := range cs {
		if c.User.Login != it.d.Who.Merge || !strings.HasPrefix(forgeapi.FirstLine(c.Body), "**Merged on approval**") {
			continue
		}
		if m := approvalByRe.FindStringSubmatch(c.Body); m != nil {
			out = append(out, fmt.Sprintf("%s merged on %s's approval", local(c.CreatedAt), m[1]))
		}
	}
	return out, nil
}

var approvalByRe = regexp.MustCompile(`on (\S+)'s approval of`)
