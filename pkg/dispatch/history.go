package dispatch

import (
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/state"
)

// stageOrder ranks the delivery stages, so a move to an earlier one reads as a
// send-back.
var stageOrder = map[string]int{
	"triage": 0, "requested": 1, "research": 2, "drafted": 3, "repro": 4, "backlog": 5,
	"implement": 6, "review": 7, "qa": 8, "merge": 9, "done": 10,
}

// verdictNote is a roster comment's first line, shortened for the history: the bold
// head of an artifact ("**Review: CLEAR**" reads "Review: CLEAR").
func verdictNote(c forgeapi.Comment) string {
	fl := strings.TrimSpace(forgeapi.FirstLine(c.Body))
	if !strings.HasPrefix(fl, "**") {
		return ""
	}
	fl = strings.TrimPrefix(fl, "**")
	if i := strings.Index(fl, "**"); i >= 0 {
		fl = fl[:i]
	}
	return strings.TrimSpace(fl)
}

// History is the item's way through the pipeline: one step per status it held, with
// who held it, the box, the verdict that ended it, and where it went. It reads
// what the plan already read (the timeline, the PR and issue comments, the boxes),
// and is for display only: no decision is made from it.
func (it *Item) History(now time.Time) ([]state.Step, error) {
	tl, err := it.Timeline()
	if err != nil {
		return nil, err
	}
	var steps []state.Step
	for _, e := range tl {
		if e.Type != "label" || e.Label == nil || e.Body != "1" || !strings.HasPrefix(e.Label.Name, "status/") {
			continue
		}
		if n := len(steps); n > 0 && steps[n-1].End.IsZero() {
			steps[n-1].End = e.CreatedAt
		}
		st := strings.TrimPrefix(e.Label.Name, "status/")
		steps = append(steps, state.Step{Stage: st, SetBy: e.User.Login, Start: e.CreatedAt, Persona: it.d.Who.StagePersona(st)})
	}
	if len(steps) == 0 {
		return nil, nil
	}

	// Verdicts: the roster's artifact comments on the issue and its PRs.
	var notes []forgeapi.Comment
	if cs, err := it.Comments(it.N); err == nil {
		notes = append(notes, cs...)
	}
	if prs, err := it.PRs(); err == nil {
		for _, p := range prs {
			if cs, err := it.Comments(p.Number); err == nil {
				notes = append(notes, cs...)
			}
		}
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].CreatedAt.Before(notes[j].CreatedAt) })
	boxes, _ := it.Boxes()

	for i := range steps {
		s := &steps[i]
		end := s.End
		if end.IsZero() {
			end = now
		}
		for _, b := range boxes {
			if !b.At.Before(s.Start) && b.At.Before(end.Add(time.Second)) && (b.Stage == s.Stage || b.Persona == s.Persona) {
				s.Box, s.Persona = b.ID, b.Persona
			}
		}
		switch {
		case s.End.IsZero():
			s.Outcome = state.OutcomeNow
		case i+1 < len(steps) && stageOrder[steps[i+1].Stage] < stageOrder[s.Stage] &&
			stageOrder[steps[i+1].Stage] >= stageOrder["implement"]:
			s.Outcome = state.OutcomeBack
		default:
			s.Outcome = state.OutcomePassed
		}
	}
	// Each verdict goes to the latest step its author held that had begun by then:
	// an agent posts its verdict and moves the label in either order, a few seconds
	// apart, so a step's verdict may come just after the step ended.
	const slack = 2 * time.Minute
	for _, c := range notes {
		who := c.User.Login
		v := verdictNote(c)
		if v == "" || !it.d.Who.Member(who) || who == it.d.Who.Guppi {
			continue
		}
		for i := len(steps) - 1; i >= 0; i-- {
			s := &steps[i]
			if s.Persona != who || s.Start.After(c.CreatedAt) {
				continue
			}
			if !s.End.IsZero() && c.CreatedAt.After(s.End.Add(slack)) {
				break
			}
			s.Verdict, s.VerdictBy, s.VerdictAt = v, who, c.CreatedAt
			break
		}
	}
	return steps, nil
}
