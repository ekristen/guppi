package dispatch

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// Artifact is a stage artifact: its kind, and the comment.
type Artifact struct {
	Kind string
	C    forgeapi.Comment
}

var (
	blockingRe = regexp.MustCompile(`^\*\*Review: BLOCKING \(\d+\)\*\*$`)
	stoppedRe  = regexp.MustCompile(`^Stopped by: (change|head moved|out of reach)\b`)
)

// Artifacts is the stage artifacts among comments, oldest first, by exact author
// and first line only.
func Artifacts(r Roster, comments []forgeapi.Comment, ref string) []Artifact {
	var out []Artifact
	for _, c := range comments {
		who, fl := c.User.Login, forgeapi.FirstLine(c.Body)
		kind := ""
		switch {
		case who == r.Dev && fl == "**Completion report** — "+ref:
			kind = "report"
		case who == r.Review && fl == "**Review: CLEAR**":
			kind = "clear"
		case who == r.Review && fl == "**Review: HUMAN REVIEW**":
			kind = "human"
		case who == r.Review && blockingRe.MatchString(fl):
			kind = "blocking"
		case who == r.QA && fl == "**Verification: VERIFIED**":
			kind = "verified"
		case who == r.QA && fl == "**Verification: REFUTED**":
			kind = "refuted"
		case who == r.QA && fl == "**Verification: NOT VERIFIED**":
			lines := strings.Split(strings.TrimSpace(c.Body), "\n")
			kind = "nv-malformed"
			if len(lines) > 1 {
				if m := stoppedRe.FindStringSubmatch(strings.TrimSpace(lines[1])); m != nil {
					kind = "nv-" + strings.ReplaceAll(m[1], " ", "-")
				}
			}
		}
		if kind != "" {
			out = append(out, Artifact{Kind: kind, C: c})
		}
	}
	return out
}

// Table is what each artifact does: the status the issue must be in, and where it
// goes.
var Table = map[string][2]string{
	"report":          {"status/implement", "status/review"},
	"clear":           {"status/review", "status/qa"},
	"blocking":        {"status/review", "status/implement"},
	"human":           {"status/review", "status/backlog"},
	"verified":        {"status/qa", "status/merge"},
	"refuted":         {"status/qa", "status/implement"},
	"nv-change":       {"status/qa", "status/implement"},
	"nv-head-moved":   {"status/qa", "status/review"},
	"nv-out-of-reach": {"status/qa", "status/merge"},
}

// SendBackKinds are the artifacts that send work back, which the cap counts.
var SendBackKinds = map[string]bool{"blocking": true, "refuted": true, "nv-change": true}

const foundHead = "### Found, not caused by this change"

func hasFound(c forgeapi.Comment) bool { return strings.Contains(c.Body, foundHead) }

var blocksItemRe = regexp.MustCompile(`(?i)Blocks this item:\s*yes`)

// blocksItem is whether a Found entry says it blocks this item: Khan files those at
// once, since the item waits on them (personas/_shared/found-bugs.md).
func blocksItem(c forgeapi.Comment) bool { return hasFound(c) && blocksItemRe.MatchString(c.Body) }

// khan says Khan is needed. KEY is the event's short name: his box is tagged with
// it, which is how the dispatcher knows he already had it. Returns 2.
func (it *Item) khan(key, why, event string) (int, error) {
	it.sayf("%s: %s", strings.ToUpper(it.d.Who.PM), why)
	ev := fmt.Sprintf("Event (dispatcher): %s Handle it under your rules.", event)
	it.KhanEvent, it.KhanKey, it.KhanWhy = ev, key, why
	it.sayf("  event: %s", ev)
	ref, env, _, err := it.d.checkout(it.ctx, it.d.Who.PM, it.Repo)
	if err != nil {
		return 0, err
	}
	extra := ""
	for _, k := range sortedKeys(env) {
		extra += fmt.Sprintf("%s=%s ", k, env[k])
	}
	it.sayf("  launch: ITEM='%s' STAGE=pm EVENT=%s FORGE=%s PORTFOLIO=%s ROLE=%s %sdist/%s/launch.sh %s %s %s %s",
		it.Ref, key, it.d.P.Kind, it.d.P.Name, it.d.P.StageRole("pm"), extra, it.d.Who.PM, it.d.P.Owner, it.Repo, ref, shellQuote(ev))
	return 2, nil
}

// FoundArtifact is a stage artifact with found bugs, on the PR it was posted to.
type FoundArtifact struct {
	PR int
	C  forgeapi.Comment
}

// foundPending is the stage artifacts on the item's PRs with a "Found, not caused
// by this change" section posted since Khan was last launched to file found bugs.
func (it *Item) foundPending() ([]FoundArtifact, error) {
	boxes, err := it.Boxes()
	if err != nil {
		return nil, err
	}
	var last time.Time
	for _, b := range boxes {
		if b.Persona == it.d.Who.PM && strings.HasPrefix(b.Event, "found") && b.At.After(last) {
			last = b.At
		}
	}
	// Before event tags, Khan was launched once per such artifact; his claim says so.
	legacy, err := it.LegacyClaims()
	if err != nil {
		return nil, err
	}
	for _, l := range legacy {
		if l.Persona == it.d.Who.PM && strings.Contains(l.Event, "Found, not caused") && l.At.After(last) {
			last = l.At
		}
	}
	prs, err := it.PRs()
	if err != nil {
		return nil, err
	}
	var out []FoundArtifact
	for _, p := range prs {
		cs, err := it.Comments(p.Number)
		if err != nil {
			return nil, err
		}
		for _, a := range Artifacts(it.d.Who, cs, it.Ref) {
			if hasFound(a.C) && utcSecond(a.C.CreatedAt).After(last) {
				out = append(out, FoundArtifact{PR: p.Number, C: a.C})
			}
		}
	}
	return out, nil
}

// fileFound is Khan's one launch to file every found bug of the run, at its end.
func (it *Item) fileFound(pend []FoundArtifact, where string) (int, error) {
	var arts []string
	for _, f := range pend {
		arts = append(arts, fmt.Sprintf("PR #%d %s by %s (%s)", f.PR, forgeapi.FirstLine(f.C.Body), f.C.User.Login, f.C.HTMLURL))
	}
	return it.khan("found", fmt.Sprintf("%d artifacts with found bugs to file, at the end of the run", len(pend)),
		fmt.Sprintf("%s on %s %s. These stage artifacts have a \"Found, not caused by this change\" "+
			"section: %s. File what they found, once per bug across all of them; the item's status is not "+
			"yours to move.", it.Ref, it.d.where(), where, strings.Join(arts, "; ")))
}
