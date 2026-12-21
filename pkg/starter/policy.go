package starter

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The presets: how much guppi does on its own.
const (
	// Careful: the PM triages and plans; an approver authorizes every build, and
	// a person merges.
	Careful = "careful"
	// Trusted: the PM authorizes small bugs and chores by the authorize rules; a
	// person still merges.
	Trusted = "trusted"
	// HandsOff: as Trusted, and guppi merges a PR whose checks pass and whose
	// review is clear, and replies on public issues.
	HandsOff = "hands-off"
)

// Presets are the presets in order, most careful first.
var Presets = []string{Careful, Trusted, HandsOff}

// DefaultProtected are the paths no change touching is authorized or merged
// without a person: CI, build and release files, dependencies, licenses, and the
// agents' own instructions.
var DefaultProtected = []string{".github/**", ".forgejo/**", ".goreleaser*", "Makefile", "Dockerfile*", "**/*.sh",
	"go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "LICENSE*", "SECURITY.md",
	"**/CLAUDE.md", "**/CLAUDE.local.md", "**/AGENTS.md", "**/.claude/**"}

// The community modes: auto takes every new outside PR; requested, only one an
// approver labels review/requested.
const (
	communityAuto      = "auto"
	communityRequested = "requested"
)

// DefaultIgnore are the logins a public portfolio's community.ignore starts with:
// the dependency bots, whose PRs would otherwise each get a safety read.
var DefaultIgnore = []string{"renovate[bot]", "dependabot[bot]"}

var botRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(\[bot\])?$`)

// Policy is the policy a newcomer picks: a preset, and what they adjusted.
type Policy struct {
	Preset string // Careful (default), Trusted or HandsOff
	// Intake is how issues enter: "label" (default: a person labels status/triage),
	// "trusted" (new issues from the trusted authors), "all" (every new issue, up
	// to IntakePerDay). New is opened from IntakeSince (default: today).
	Intake       string
	IntakePerDay int    // for "all"; default 10
	IntakeSince  string // YYYY-MM-DD
	MaxInFlight  int    // builds at once; default 2
	MergeMethod  string // squash (default), merge, rebase: for HandsOff
	// Protected are the protected paths; nil is DefaultProtected.
	Protected []string
	// TrustedAuthors are whose issues the PM may authorize (and "trusted"
	// intake takes); nil is the approvers.
	TrustedAuthors []string
	// Community is how outside PRs come to be reviewed: "auto" (the default for
	// a public kind: each new one, from CommunitySince, default today) or
	// "requested" (the default for a private one: only on an approver's label).
	Community      string
	CommunitySince string // YYYY-MM-DD
	// CommunityIgnore are the logins auto leaves alone; nil is DefaultIgnore.
	CommunityIgnore []string
	// public is whether the kind is Public: only a public portfolio replies on
	// public issues.
	public bool
}

// kindDefaults fills what KIND decides and the newcomer left unset.
func (p *Policy) kindDefaults(kind string) {
	p.public = kind != Private
	if strings.TrimSpace(p.Community) == "" {
		p.Community = communityRequested
		if p.public {
			p.Community = communityAuto
		}
	}
	if p.CommunityIgnore == nil {
		p.CommunityIgnore = DefaultIgnore
	}
}

// normalize fills the defaults and says what can't be written.
func (p *Policy) normalize() []string {
	var bad []string
	p.Preset = strings.ToLower(strings.TrimSpace(p.Preset))
	switch p.Preset {
	case "":
		p.Preset = Careful
	case "handsoff", "hands_off":
		p.Preset = HandsOff
	case Careful, Trusted, HandsOff:
	default:
		bad = append(bad, fmt.Sprintf("policy %q: %s", p.Preset, strings.Join(Presets, ", ")))
	}
	p.Intake = strings.ToLower(strings.TrimSpace(p.Intake))
	switch p.Intake {
	case "":
		p.Intake = "label"
	case "label", "trusted", "all":
	default:
		bad = append(bad, fmt.Sprintf("intake %q: label, trusted or all", p.Intake))
	}
	if p.Intake == "all" && p.IntakePerDay <= 0 {
		p.IntakePerDay = 10
	}
	p.IntakeSince = strings.TrimSpace(p.IntakeSince)
	if p.IntakeSince == "" {
		p.IntakeSince = time.Now().UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", p.IntakeSince); err != nil {
		bad = append(bad, fmt.Sprintf("intake since %q: a date, YYYY-MM-DD", p.IntakeSince))
	}
	if p.MaxInFlight == 0 {
		p.MaxInFlight = 2
	}
	if p.MaxInFlight < 1 || p.MaxInFlight > 20 {
		bad = append(bad, fmt.Sprintf("max in flight %d: 1 to 20", p.MaxInFlight))
	}
	p.MergeMethod = strings.ToLower(strings.TrimSpace(p.MergeMethod))
	switch p.MergeMethod {
	case "":
		p.MergeMethod = "squash"
	case "squash", "merge", "rebase":
	default:
		bad = append(bad, fmt.Sprintf("merge method %q: squash, merge or rebase", p.MergeMethod))
	}
	if p.Protected == nil {
		p.Protected = DefaultProtected
	} else {
		var out []string
		for _, g := range p.Protected {
			if g = strings.TrimSpace(g); g != "" {
				if strings.ContainsAny(g, "\"\n") {
					bad = append(bad, fmt.Sprintf("protected path %q: no quotes", g))
				}
				out = append(out, g)
			}
		}
		p.Protected = out
	}
	p.Community = strings.ToLower(strings.TrimSpace(p.Community))
	switch p.Community {
	case "":
		p.Community = communityRequested
	case communityAuto, communityRequested:
	default:
		bad = append(bad, fmt.Sprintf("community %q: auto or requested", p.Community))
	}
	p.CommunitySince = strings.TrimSpace(p.CommunitySince)
	if p.CommunitySince == "" {
		p.CommunitySince = time.Now().UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", p.CommunitySince); err != nil {
		bad = append(bad, fmt.Sprintf("community since %q: a date, YYYY-MM-DD", p.CommunitySince))
	}
	p.CommunityIgnore = clean(p.CommunityIgnore)
	for _, l := range p.CommunityIgnore {
		if !botRe.MatchString(l) {
			bad = append(bad, fmt.Sprintf("community ignore %q is not a login", l))
		}
	}
	p.TrustedAuthors = clean(p.TrustedAuthors)
	for _, l := range p.TrustedAuthors {
		if !loginRe.MatchString(l) {
			bad = append(bad, fmt.Sprintf("trusted author %q is not a login", l))
		}
	}
	return bad
}

// policyYAML is the portfolio's policy: block.
func (s *Starter) policyYAML() string {
	p := s.Policy
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	w("\n# How much guppi does on its own: %s (guppi config init's presets: %s).\npolicy:\n", p.Preset,
		strings.Join(Presets, ", "))
	switch p.Preset {
	case Careful:
		w("  # off: the PM triages and plans, and an approver authorizes every build\n" +
			"  # (comment \"build\", or move it to status/implement). shadow, then on, lets the\n" +
			"  # PM authorize by the rules under authorize once you trust them.\n  mode: off\n")
	default:
		w("  # on: the PM authorizes a build by the rules under authorize; anything else\n" +
			"  # waits for an approver. off puts every build back in a person's hands.\n  mode: on\n")
	}
	w("  max_in_flight: %d\n  max_repro_in_flight: 1\n  send_backs: {max_rounds: 3}\n", p.MaxInFlight)
	switch p.Intake {
	case "label":
		w("  # New issues enter when a person labels them status/triage.\n  intake: {mode: label}\n")
	case "trusted":
		w("  # New issues from the trusted authors enter on their own, from %s.\n"+
			"  intake: {mode: trusted, since: %q}\n", p.IntakeSince, p.IntakeSince)
	case "all":
		w("  # Every new issue enters on its own, from %s, at most %d a day.\n"+
			"  intake: {mode: all, since: %q, max_per_day: %d}\n", p.IntakeSince, p.IntakePerDay, p.IntakeSince,
			p.IntakePerDay)
	}
	if p.Community == communityAuto {
		w("  # Pull requests from outside the team: each one opened from %s gets a tracking\n"+
			"  # issue and a safety read of each head, and nothing of it runs until an approver\n"+
			"  # labels it review/requested. ignore: logins left alone (the dependency bots).\n",
			p.CommunitySince)
		ignore := make([]string, len(p.CommunityIgnore))
		for i, l := range p.CommunityIgnore {
			ignore[i] = fmt.Sprintf("%q", l)
		}
		w("  community: {mode: auto, since: %q, ignore: %s}\n", p.CommunitySince, list(ignore))
	} else {
		w("  # Pull requests from outside the team are reviewed only when an approver labels\n" +
			"  # one review/requested. auto (with since) takes every new one.\n  community: {mode: requested}\n")
	}
	w("  authorize:\n    classes: [class/bug, class/chore]\n    max_estimate: 1d\n    min_confidence: medium\n")
	if len(p.TrustedAuthors) > 0 {
		w("    trusted_authors: %s\n", list(p.TrustedAuthors))
		w("  # trusted_code defaults to the approvers.\n")
	} else {
		w("  # trusted_code and authorize.trusted_authors default to the approvers.\n")
	}
	if p.Preset == HandsOff && s.Portfolio == "private" {
		// config check holds a portfolio named private to no merging and no replies.
		w("  # A portfolio named private is never auto-merged and never replies on issues\n" +
			"  # (guppi config check): a person merges.\n")
		w("  merge: {enabled: false, method: %s}\n  public_replies: {enabled: false}\n", p.MergeMethod)
	} else if p.Preset == HandsOff {
		w("  # guppi merges the developer's PR for an item the PM authorized, once checks\n" +
			"  # pass, the review is clear and QA verified it, never one touching a protected\n" +
			"  # path.\n")
		w("  # authors: whose PRs it merges, by persona name or login: the developer's.\n")
		w("  merge: {enabled: true, method: %s, require_checks: true, authors: [%s]}\n", p.MergeMethod, s.developer())
		if p.public {
			w("  # On an outsider's issue: one fixed template, never free text, at most 3 an issue.\n" +
				"  public_replies: {enabled: true, templates: [reproduced, need-info, fixed]}\n")
		} else {
			w("  # A private portfolio's issues aren't public: no replies.\n  public_replies: {enabled: false}\n")
		}
	} else {
		w("  # Off until you choose: a person merges, and nothing replies on public issues.\n")
		w("  merge: {enabled: false, method: %s}\n  public_replies: {enabled: false}\n", p.MergeMethod)
	}
	w("  found_bugs: {max_depth: 1, max_per_day: 6}\n")
	w("  # No change touching these is authorized or merged without a person.\n  protected_paths:")
	if len(p.Protected) == 0 {
		w(" []\n")
	} else {
		w("\n")
		for _, g := range p.Protected {
			w("    - %q\n", g)
		}
	}
	return b.String()
}

// developer is the persona holding implement.
func (s *Starter) developer() string {
	for _, st := range s.stages() {
		if st[0] == "implement" {
			return st[1]
		}
	}
	return "developer"
}
