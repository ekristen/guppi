package dispatch

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// The merge gate: skills/merge-pr as code. The same fourteen checks, run by the
// dispatcher, which merges and writes as itself: no box, no agent. On GitHub the
// merge is made with a token for that one repository's contents, revoked after
// (Dispatcher.mergeToken); nothing here judges a finding.

// mergeAuthor is whether WHO is one of AUTHORS (merge.authors): forge logins, so a
// roster author, known here by its name, counts by its login on the forge.
func (d *Dispatcher) mergeAuthor(authors []string, who string) bool {
	if contains(authors, who) || contains(authors, d.P.Login(who)) {
		return true
	}
	// A persona's name stands for its account: "developer" is developer-acme[bot]
	// on GitHub, whatever the App came to be called.
	for _, a := range authors {
		if d.P.Login(a) == who {
			return true
		}
	}
	return false
}

// mergesOwn is whether LOGIN is the account that merges: whatever merge.authors
// says, a PR by it is never merged by it.
func (d *Dispatcher) mergesOwn(login string) bool {
	return login == d.Who.Merge || login == d.P.Login(d.Who.Merge)
}

// GlobRe is a protected_paths glob as a regexp: ** spans directories, * and ? don't.
func GlobRe(g string) *regexp.Regexp {
	var b strings.Builder
	for i := 0; i < len(g); {
		switch {
		case strings.HasPrefix(g[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(g[i:], "**"):
			b.WriteString(".*")
			i += 2
		case g[i] == '*':
			b.WriteString("[^/]*")
			i++
		case g[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(g[i : i+1]))
			i++
		}
	}
	return regexp.MustCompile(`^(?:` + b.String() + `)\z`)
}

// repoGlob matches a merge.repos pattern against owner/repo: * spans no slash.
func repoGlob(g, full string) bool {
	re := regexp.MustCompile(`^(?:` + strings.ReplaceAll(regexp.QuoteMeta(g), `\*`, `[^/]*`) + `)$`)
	return re.MatchString(full)
}

// behindBase is how many commits the base branch has that head lacks. Two PRs
// verified apart can still break once both are on the base (a lint threshold, a
// duplicate name), so the gate merges only a head that already contains the tip.
func (it *Item) behindBase(head, base string) (int, error) {
	b, err := it.d.F.Branch(it.ctx, it.d.P.Owner, it.Repo, base)
	if err != nil {
		return 0, err
	}
	c, err := it.d.F.Compare(it.ctx, it.d.P.Owner, it.Repo, head, b.Commit.ID)
	if err != nil {
		return 0, err
	}
	return c.TotalCommits, nil
}

// GateFacts are what the merge comment cites.
type GateFacts struct {
	PR       int    `json:"pr,omitempty"`
	Head     string `json:"h,omitempty"`
	Rev, Ver string `json:"-"`
	Checks   int    `json:"checks,omitempty"`
	Files    int    `json:"files,omitempty"`
}

func (f GateFacts) String() string {
	return fmt.Sprintf("{pr: %d, h: %q, rev: %q, ver: %q, checks: %d, files: %d}",
		f.PR, f.Head, f.Rev, f.Ver, f.Checks, f.Files)
}

// GateChecks runs the checklist over one PR. It returns the first failure ("" when
// every check passes) and the facts for the comment. replay skips what only holds
// before the merge (status, open PR, mergeable), to compare against a past merge.
func (it *Item) GateChecks(prNum int, pol *policy.Lab, replay bool) (string, GateFacts, error) {
	var f GateFacts
	m := pol.Merge
	if !pol.ModeOn() || m == nil || !m.Enabled {
		return "1: policy mode is not on, or merge.enabled is not true", f, nil
	}
	full := it.d.P.Owner + "/" + it.Repo
	in := false
	for _, g := range m.Repos {
		in = in || repoGlob(g, full)
	}
	for _, g := range m.ExcludeRepos {
		if repoGlob(g, full) {
			in = false
		}
	}
	if !in {
		return fmt.Sprintf("2: %s is not in merge.repos, or is excluded", full), f, nil
	}
	if !replay {
		_, by, err := it.StatusSetAt()
		if err != nil {
			return "", f, err
		}
		if it.Status != "status/merge" || !it.d.Who.GateSetter(by) {
			return fmt.Sprintf("3: %s set by %s, not status/merge set by %s or %s", orNone(it.Status), orNone(by), it.d.Who.Guppi, it.d.Who.PM), f, nil
		}
	}
	by, err := it.LabelAddedBy("auto/authorized")
	if err != nil {
		return "", f, err
	}
	if !it.Has("auto/authorized") || by != it.d.Who.PM {
		return fmt.Sprintf("4: auto/authorized is missing or was not added by %s", it.d.Who.PM), f, nil
	}
	var needs []string
	for l := range it.Labels {
		if strings.HasPrefix(l, "needs/") {
			needs = append(needs, l)
		}
	}
	sort.Strings(needs)
	if len(needs) > 0 {
		return "5: it carries " + strings.Join(needs, ", "), f, nil
	}
	if !replay {
		prs, err := it.PRs()
		if err != nil {
			return "", f, err
		}
		closesRe := regexp.MustCompile(fmt.Sprintf(`(?m)^Closes %s#%d\b`, regexp.QuoteMeta(full), it.N))
		var open, closes []forgeapi.PullRequest
		for _, p := range prs {
			if p.State == "open" {
				open = append(open, p)
				if closesRe.MatchString(p.Body) {
					closes = append(closes, p)
				}
			}
		}
		if len(open) != 1 || len(closes) != 1 {
			return fmt.Sprintf("6: %d open PRs link it, %d with Closes; paired work is the operator's", len(open), len(closes)), f, nil
		}
		prNum = closes[0].Number
	}
	pr, err := it.PR(prNum)
	if err != nil {
		return "", f, err
	}
	h := pr.Head.SHA
	f.PR, f.Head = pr.Number, h
	if it.d.mergesOwn(pr.User.Login) {
		return fmt.Sprintf("7: PR #%d is by %s, the account that merges: nobody merges their own", pr.Number, pr.User.Login), f, nil
	}
	if !it.d.mergeAuthor(m.Authors, pr.User.Login) {
		return fmt.Sprintf("7: PR #%d is by %s, not in merge.authors", pr.Number, pr.User.Login), f, nil
	}
	repo, err := it.d.F.Repo(it.ctx, it.d.P.Owner, it.Repo)
	if err != nil {
		return "", f, err
	}
	def := repo.DefaultBranch
	if pr.Base.Ref != def {
		return fmt.Sprintf("8: PR #%d targets %s, not %s", pr.Number, pr.Base.Ref, def), f, nil
	}
	cs, err := it.Comments(pr.Number)
	if err != nil {
		return "", f, err
	}
	names := func(c forgeapi.Comment, re *regexp.Regexp) bool {
		mm := re.FindStringSubmatch(c.Body)
		return mm != nil && strings.HasPrefix(h, mm[1])
	}
	var rev, ver []forgeapi.Comment
	for _, c := range cs {
		fl := forgeapi.FirstLine(c.Body)
		if c.User.Login == it.d.Who.Review && strings.HasPrefix(fl, "**Review:") {
			rev = append(rev, c)
		}
		if c.User.Login == it.d.Who.QA && strings.HasPrefix(fl, "**Verification:") {
			ver = append(ver, c)
		}
	}
	if len(rev) == 0 || forgeapi.FirstLine(rev[len(rev)-1].Body) != "**Review: CLEAR**" || !names(rev[len(rev)-1], reviewedRe) {
		return fmt.Sprintf("9: %s's latest review is not CLEAR at `%s`", it.d.Who.Review, short12(h)), f, nil
	}
	if len(ver) == 0 || forgeapi.FirstLine(ver[len(ver)-1].Body) != "**Verification: VERIFIED**" || !names(ver[len(ver)-1], verifiedRe) {
		return fmt.Sprintf("10: %s's latest verification is not VERIFIED at `%s`", it.d.Who.QA, short12(h)), f, nil
	}
	lr, lv := rev[len(rev)-1], ver[len(ver)-1]
	f.Rev, f.Ver = lr.HTMLURL, lv.HTMLURL
	last := lr.CreatedAt
	if lv.CreatedAt.After(last) {
		last = lv.CreatedAt
	}
	badRe := regexp.MustCompile(`BLOCKING|REFUTED|NOT VERIFIED`)
	var bad *forgeapi.Comment
	for i := range cs {
		c := cs[i]
		if (c.User.Login == it.d.Who.Review || c.User.Login == it.d.Who.QA) && c.CreatedAt.After(last) && badRe.MatchString(forgeapi.FirstLine(c.Body)) {
			bad = &cs[i]
		}
	}
	if bad != nil {
		return fmt.Sprintf("11: %s posted %q after the verdicts", bad.User.Login, forgeapi.FirstLine(bad.Body)), f, nil
	}
	cst, err := it.d.F.Statuses(it.ctx, it.d.P.Owner, it.Repo, h)
	if err != nil {
		return "", f, err
	}
	for _, s := range cst.Statuses {
		v := s.Status
		if v == "" {
			v = s.State
		}
		if v != "success" && v != "neutral" && v != "skipped" {
			return fmt.Sprintf("12: a status on `%s` has not succeeded", short12(h)), f, nil
		}
	}
	if len(cst.Statuses) == 0 && (m.RequireChecks == nil || *m.RequireChecks) {
		return fmt.Sprintf("12: no check ran on `%s` and merge.require_checks is not false", short12(h)), f, nil
	}
	f.Checks = len(cst.Statuses)
	if !replay && (pr.Mergeable == nil || !*pr.Mergeable) {
		return fmt.Sprintf("13: the forge reports PR #%d not mergeable", pr.Number), f, nil
	}
	if !replay {
		behind, err := it.behindBase(h, def)
		if err != nil {
			return "", f, err
		}
		if behind > 0 {
			return fmt.Sprintf("13: PR #%d is behind %s by %d commit(s); it was verified without them", pr.Number, def, behind), f, nil
		}
	}
	files, err := it.d.F.Files(it.ctx, it.d.P.Owner, it.Repo, pr.Number)
	if err != nil {
		return "", f, err
	}
	if contains(pol.DependencyBots, pr.User.Login) {
		for _, x := range files {
			if !contains(pol.DependencyFiles, x.Filename) {
				return fmt.Sprintf("14: a dependency PR changes %s, outside dependency_files", x.Filename), f, nil
			}
		}
	} else {
		var globs []*regexp.Regexp
		for _, g := range pol.ProtectedPaths {
			globs = append(globs, GlobRe(g))
		}
		for _, x := range files {
			for _, g := range globs {
				for _, name := range []string{x.Filename, x.PreviousFilename} {
					if name != "" && g.MatchString(name) {
						return "14: it changes protected path " + name, f, nil
					}
				}
			}
		}
	}
	f.Files = len(files)
	return "", f, nil
}

func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// gateSpoke is the merge gate's comment since the item last reached status/merge.
func (it *Item) gateSpoke() (*forgeapi.Comment, error) {
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return nil, err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return nil, err
	}
	var said *forgeapi.Comment
	for i := range cs {
		c := cs[i]
		fl := forgeapi.FirstLine(c.Body)
		if c.User.Login == it.d.Who.Merge && !setAt.IsZero() && !c.CreatedAt.Before(setAt) &&
			(strings.HasPrefix(fl, "**Auto-merged") || strings.HasPrefix(fl, "**Not auto-merged")) {
			said = &cs[i]
		}
	}
	return said, nil
}

// MergeGate runs the checklist and merges, or posts why not. It returns a one-line
// outcome.
func (it *Item) MergeGate(dry bool) (string, error) {
	pol, err := policy.Load()
	if err != nil {
		return "", err
	}
	if c, err := it.gateSpoke(); err != nil || c != nil {
		if err != nil {
			return "", err
		}
		return "already decided: " + forgeapi.FirstLine(c.Body), nil
	}
	fail, f, err := it.GateChecks(0, pol, false)
	if err != nil {
		return "", err
	}
	post := func(body string) error {
		it.sayf("  comment as %s: %s", it.d.Who.Merge, strings.SplitN(body, "\n", 2)[0])
		if dry {
			return nil
		}
		_, err := it.d.F.Comment(it.ctx, it.d.P.Owner, it.Repo, it.N, body, it.d.Who.Merge)
		return err
	}
	if fail != "" {
		if err := post(fmt.Sprintf("**Not auto-merged** — %s\n\nCheck %s. The operator merges this one, or sends it back.", it.Ref, fail)); err != nil {
			return "", err
		}
		return "not merged: check " + fail, nil
	}
	method := pol.MergeMethod()
	if dry {
		return fmt.Sprintf("would merge PR #%d at %s by %s", f.PR, short12(f.Head), method), nil
	}
	refused, err := it.d.F.Merge(it.ctx, it.d.P.Owner, it.Repo, f.PR, forgeapi.Merge{Method: method, Head: f.Head}, it.d.Who.Merge)
	if err != nil {
		return "", err
	}
	if refused != nil {
		code, body := refused.Code, refused.Body
		if err := post(fmt.Sprintf("**Not auto-merged** — %s\n\nThe merge of PR #%d pinned to `%s` was refused: HTTP %d %s. "+
			"The operator merges this one, or sends it back.", it.Ref, f.PR, f.Head, code, trim(body, 160))); err != nil {
			return "", err
		}
		return fmt.Sprintf("not merged: the forge answered HTTP %d", code), nil
	}
	msg := fmt.Sprintf("**Auto-merged (policy %s)** — %s\n\nPR %s/%s#%d at `%s`, by %s.\nReview: CLEAR at `%s` (%s). "+
		"Verification: VERIFIED at `%s` (%s).\nChecks: %d passed on `%s`. Paths: none protected (%d files).",
		it.d.P.Name, it.Ref, it.d.P.Owner, it.Repo, f.PR, f.Head, method, f.Head, f.Rev, f.Head, f.Ver, f.Checks, f.Head, f.Files)
	if err := post(msg); err != nil {
		return "", err
	}
	if err := it.d.F.AddLabels(it.ctx, it.d.P.Owner, it.Repo, it.N, []string{"auto/merged"}, it.d.Who.Merge); err != nil {
		return "", err
	}
	return fmt.Sprintf("merged PR #%d at %s by %s", f.PR, short12(f.Head), method), nil
}
