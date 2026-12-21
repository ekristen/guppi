package dispatch

import (
	"strings"

	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// Roster is who the protocol deals with in a portfolio: the persona that holds
// each stage (its forge account has the persona's name, portfolio.Load checks),
// and the dispatcher's own account. It is read from portfolios/<name>.yaml; the
// stages and what counts as each one's verdict are guppi's.
type Roster struct {
	PM       string // triage, planning, decisions: Khan
	Research string // research questions
	Repro    string // reproductions
	Dev      string // implements, and posts the completion report
	Review   string // reviews
	QA       string // verifies
	Merge    string // who merges, comments and labels as the merge gate: the dispatcher
	Guppi    string // the dispatcher's own account

	accounts   map[string]bool // every persona account on the forge, and guppi's
	noCheckout map[string]bool // personas whose stage boxes never get the repository
	roles      map[string]string
	names      map[string]portfolio.PersonaName
}

// Name is how log lines and posts call persona WHO mid-sentence, the way the
// compiled prose does (persona.ProseName): "Picard", "the PM".
func (r Roster) Name(who string) string {
	n := r.names[who]
	lower, _ := persona.ProseName(who, n.Display, n.From)
	return lower
}

// NameStart is Name at a sentence's start: "Picard", "The PM".
func (r Roster) NameStart(who string) string {
	n := r.names[who]
	_, upper := persona.ProseName(who, n.Display, n.From)
	return upper
}

// PMName is how text calls whoever holds the pm stage, mid-sentence.
func (r Roster) PMName() string { return r.Name(r.PM) }

// PMNameStart is PMName at a sentence's start.
func (r Roster) PMNameStart() string { return r.NameStart(r.PM) }

// NewRoster is portfolio P's roster.
func NewRoster(p *portfolio.Portfolio) Roster {
	r := Roster{
		PM: p.Who("pm"), Research: p.Who("research"), Repro: p.Who("repro"), Dev: p.Who("implement"),
		Review: p.Who("review"), QA: p.Who("qa"), Merge: p.Who("merge"), Guppi: p.Dispatcher,
		accounts: map[string]bool{p.Dispatcher: true}, noCheckout: map[string]bool{}, roles: map[string]string{},
		names: p.Names,
	}
	// The forge reports the roster's logins by name (forgeapi.WithAccounts), so
	// both count: a persona's login, and the name it is read as.
	for name, a := range p.Accounts {
		r.accounts[a] = true
		r.accounts[name] = true
	}
	for name, s := range p.Stages {
		if !s.HasCheckout() {
			r.noCheckout[s.Persona] = true
		}
		r.roles[name] = s.Role
	}
	return r
}

// Member is whether LOGIN is one of the roster's accounts rather than a person.
func (r Roster) Member(login string) bool { return r.accounts[login] }

// Writer is whether LOGIN writes the dispatcher's records and mechanical moves:
// guppi, and Khan before guppi existed.
func (r Roster) Writer(login string) bool { return login == r.Guppi || login == r.PM }

// GateSetter is whether LOGIN may set status/merge for the gate to act on it.
func (r Roster) GateSetter(login string) bool { return login == r.Guppi || login == r.PM }

// HasCheckout is whether WHO's boxes may get the repository.
func (r Roster) HasCheckout(who string) bool { return !r.noCheckout[who] }

// Role is the role the portfolio gives STAGE's box; empty is its identity's.
func (r Roster) Role(stage string) string { return r.roles[stage] }

// Owns is whether WHO may post an artifact of KIND (the bold head verdictRe
// matched).
func (r Roster) Owns(kind, who string) bool {
	switch kind {
	case "Completion report":
		return who == r.Dev
	case "Review: ":
		return who == r.Review
	case "Verification: ":
		return who == r.QA
	case "Reproduction: ":
		return who == r.Repro
	case "Auto-merged", "Not auto-merged", "Merged on approval":
		return who == r.Merge
	case "Research":
		return who == r.PM || who == r.Research
	case "Authorized", "Scope", "Plan", "Fix needed", "Decision needed":
		return who == r.PM
	case "Changes requested":
		return who == r.Guppi
	}
	return false
}

// StagePersona is who holds a status's work, for a status with no box to say so.
func (r Roster) StagePersona(status string) string {
	switch status {
	case "triage", "requested", "backlog":
		return r.PM
	case "research":
		return r.Research
	case "repro":
		return r.Repro
	case "implement":
		return r.Dev
	case "review":
		return r.Review
	case "qa":
		return r.QA
	case "merge":
		return r.Merge
	}
	return ""
}

// Stage is a status the dispatcher launches for: the stage, who holds it, and the
// tail of the prompt.
type Stage struct {
	Name    string
	Persona string
	Tail    string
}

// stageTails are the statuses the dispatcher launches a stage box for, with the
// stage and the prompt's tail. Khan's statuses are launched by events, not here.
var stageTails = map[string][2]string{
	"status/implement": {"implement", "moved to status/implement. Deliver {ref} under your rules."},
	"status/review":    {"review", "moved to status/review; its PR is {owner}/{repo}#{pr}. Review it under your rules."},
	"status/qa":        {"qa", "moved to status/qa; its PR is {owner}/{repo}#{pr}. Verify it under your rules."},
	"status/repro":     {"repro", "moved to status/repro. Reproduce it under your rules."},
	"status/research":  {"research", "moved to status/research. Answer {pm}'s **Research question** on it under your rules."},
}

// Stage is the stage box STATUS launches, if any.
func (r Roster) Stage(status string) (Stage, bool) {
	t, ok := stageTails[status]
	if !ok {
		return Stage{}, false
	}
	who := map[string]string{"implement": r.Dev, "review": r.Review, "qa": r.QA, "repro": r.Repro,
		"research": r.Research}[t[0]]
	return Stage{Name: t[0], Persona: who, Tail: t[1]}, true
}

// capitalize is a persona's name as prose writes it: Mulder, not mulder.
func capitalize(name string) string {
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
