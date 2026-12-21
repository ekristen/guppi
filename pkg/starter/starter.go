// Package starter writes a newcomer's configuration: only their own files, over
// the personas, skills and roles guppi ships. One writer for every way in: the
// `guppi config init --starter` flags, a setup form, the guppi-setup skill.
package starter

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Starter is what a newcomer answers.
type Starter struct {
	Portfolio string   // the portfolio's name: portfolios/<name>.yaml
	Forge     string   // "github", or a Forgejo's host (forge.example.com)
	Owner     string   // the organization or user whose repositories are in scope
	Inbox     string   // the private repository for guppi's records; default ops-<portfolio>
	Operator  string   // the handle posted text uses: "@alice", "@org/team"
	Name      string   // what a session calls the operator; default the handle
	Approvers []string // logins whose decisions count; default the handle's login
	Reviewers []string // whose review a PR waiting on a person's merge requests; default the approvers
	// Voice is how the operator wants a session to speak to them, free prose for
	// personas/_shared/operator.local.md; a placeholder comment when empty.
	Voice string
	// Cast is who holds the stages: "roles" (or empty) for the role personas (pm,
	// researcher, qa, developer, reviewer), a cast's ID (Casts: bobiverse, the
	// shipped characters, expanse, lotr, ...), or "custom" with Names.
	Cast string
	// Names are a custom cast's persona names, by role (pm, researcher, qa,
	// developer, reviewer).
	Names map[string]string
	// Characters is Cast "bobiverse", the shipped characters (the old flag).
	Characters bool
	// Kind is Public (open source, the default) or Private (not open source, or
	// anything else). It only picks the suggested portfolio name and the starting
	// policy; nothing reads it afterwards, and a GitHub portfolio can be either.
	Kind string
	// Policy is how much guppi does on its own (policy.go).
	Policy Policy
}

// The kinds.
const (
	Public  = "public"
	Private = "private"
)

var (
	nameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	loginRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	hostRe  = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)
)

// Normalize fills the defaults and refuses what can't be written.
func (s *Starter) Normalize() error {
	s.Portfolio, s.Forge, s.Owner = strings.TrimSpace(s.Portfolio), strings.TrimSpace(s.Forge), strings.TrimSpace(s.Owner)
	s.Operator, s.Name, s.Inbox = strings.TrimSpace(s.Operator), strings.TrimSpace(s.Name), strings.TrimSpace(s.Inbox)
	if s.Forge == "" {
		s.Forge = "github"
	}
	s.Forge = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s.Forge, "https://"), "http://"), "/")
	if s.Forge == "github.com" {
		s.Forge = "github"
	}
	var bad []string
	s.Kind = strings.ToLower(strings.TrimSpace(s.Kind))
	switch s.Kind {
	case "", "oss", "open-source", Public:
		s.Kind = Public
	case Private:
	default:
		bad = append(bad, fmt.Sprintf("kind %q: public (open source) or private", s.Kind))
	}
	if s.Portfolio == "" {
		s.Portfolio = s.SuggestedName()
	}
	if !nameRe.MatchString(s.Portfolio) {
		bad = append(bad, fmt.Sprintf("portfolio %q: lowercase letters, digits and dashes", s.Portfolio))
	}
	if !s.GitHub() && !hostRe.MatchString(s.Forge) {
		bad = append(bad, fmt.Sprintf("forge %q: github, or a Forgejo's host name", s.Forge))
	}
	if !loginRe.MatchString(s.Owner) {
		bad = append(bad, "owner: the organization or user whose repositories guppi works (required)")
	}
	if s.Inbox == "" {
		s.Inbox = "ops-" + s.Portfolio
	}
	if !loginRe.MatchString(s.Inbox) {
		bad = append(bad, fmt.Sprintf("inbox %q: a repository name", s.Inbox))
	}
	if s.Operator != "" && !strings.HasPrefix(s.Operator, "@") {
		s.Operator = "@" + s.Operator
	}
	if login, ok := strings.CutPrefix(s.Operator, "@"); ok && login != "" && !strings.Contains(login, "/") && len(s.Approvers) == 0 {
		s.Approvers = []string{login}
	}
	s.Approvers, s.Reviewers = clean(s.Approvers), clean(s.Reviewers)
	if len(s.Approvers) == 0 {
		bad = append(bad, "approvers: at least one login whose decisions count (or an operator handle that is one user, @alice)")
	}
	if s.Operator == "" && len(s.Approvers) > 0 {
		s.Operator = "@" + s.Approvers[0]
	}
	for _, l := range append(append([]string{}, s.Approvers...), s.Reviewers...) {
		if !loginRe.MatchString(l) {
			bad = append(bad, fmt.Sprintf("%q is not a login (no @, no teams)", l))
		}
	}
	if s.Name == "" {
		s.Name = s.Operator
	}
	if strings.ContainsAny(s.Name+s.Operator, "\n\"") {
		bad = append(bad, "operator and name: one line, no double quotes")
	}
	if s.Characters && (s.Cast == "" || s.Cast == "roles") {
		s.Cast = "bobiverse"
	}
	s.Cast = strings.ToLower(strings.TrimSpace(s.Cast))
	bad = append(bad, s.checkCast()...)
	s.Policy.kindDefaults(s.Kind)
	bad = append(bad, s.Policy.normalize()...)
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "; "))
	}
	return nil
}

// clean is VS trimmed, without @, empties and repeats, split on commas too.
func clean(vs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range vs {
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimPrefix(strings.TrimSpace(p), "@")
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// SuggestedName is the portfolio name the starter offers: private for a private
// kind; for a public one oss, or lab on a Forgejo.
func (s *Starter) SuggestedName() string {
	switch {
	case s.Kind == Private:
		return "private"
	case s.GitHub():
		return "oss"
	}
	return "lab"
}

// GitHub is whether the portfolio is on github.com.
func (s *Starter) GitHub() bool { return s.Forge == "github" }

// forgeName is the forges/<name>.yaml the portfolio names.
func (s *Starter) forgeName() string {
	if s.GitHub() {
		return "github"
	}
	return strings.Split(strings.Split(s.Forge, ":")[0], ".")[0]
}

// stages is who holds each stage: the role personas, or the characters.
func (s *Starter) stages() [][2]string {
	who := map[string]string{}
	for _, r := range castRoles {
		who[r] = r
	}
	if c := s.cast(); c != nil {
		for _, m := range c.Members {
			who[m.Role] = m.Name
		}
	}
	var out [][2]string
	for _, st := range stageRoles {
		out = append(out, [2]string{st[0], who[st[1]]})
	}
	return out
}

// member is the cast member persona NAME is, or nil (a role persona, or a
// shipped character).
func (s *Starter) member(name string) *Member {
	c := s.cast()
	if c == nil || c.Shipped {
		return nil
	}
	for i := range c.Members {
		if c.Members[i].Name == name {
			return &c.Members[i]
		}
	}
	return nil
}

// Personas are the personas the starter stages, sorted.
func (s *Starter) Personas() []string {
	seen := map[string]bool{}
	var out []string
	for _, st := range s.stages() {
		if !seen[st[1]] {
			seen[st[1]] = true
			out = append(out, st[1])
		}
	}
	sort.Strings(out)
	return out
}

func list(vs []string) string { return "[" + strings.Join(vs, ", ") + "]" }

// Files is every file the starter writes, by path under the configuration. S must
// be normalized.
func (s *Starter) Files() map[string]string {
	out := map[string]string{}
	head := "# Written by guppi config init --starter. Yours to edit; `guppi config check` says what's wrong.\n"
	if s.GitHub() {
		out["forges/github.yaml"] = head + "kind: github\n"
	} else {
		out["forges/"+s.forgeName()+".yaml"] = head + "kind: forgejo\nhost: " + s.Forge + "\n"
	}
	out["usage.json"] = "{}\n"

	var p strings.Builder
	p.WriteString(head)
	fmt.Fprintf(&p, "forge: %s\nowner: %s\n", s.forgeName(), s.Owner)
	fmt.Fprintf(&p, "# A private repository under the owner, for guppi's run records and digests.\ninbox: %s\n", s.Inbox)
	p.WriteString("dispatcher: guppi\n")
	if s.GitHub() {
		p.WriteString("# guppi's own GitHub App, which it dispatches and merges as: its login and client ID.\n" +
			"# dispatcher_account: \"guppi-" + s.Owner + "[bot]\"\n# dispatcher_app: Iv1.xxxxxxxxxxxxxxxx\n")
	}
	p.WriteString("\n# Who decides. Approvers' comments, labels and reviews are decisions; reviewers get\n" +
		"# the review requests on PRs that wait on a person's merge.\noperator:\n")
	fmt.Fprintf(&p, "  name: %q\n  handle: %q\n  approvers: %s\n", s.Name, s.Operator, list(s.Approvers))
	if len(s.Reviewers) > 0 {
		fmt.Fprintf(&p, "  reviewers: %s\n", list(s.Reviewers))
	}
	p.WriteString("\n# Who holds each stage. One persona may hold several.\nstages:\n")
	for _, st := range s.stages() {
		fmt.Fprintf(&p, "  %s: {persona: %s}\n", st[0], st[1])
	}
	p.WriteString(s.policyYAML())
	out["portfolios/"+s.Portfolio+".yaml"] = p.String()

	for _, n := range s.Personas() {
		var b strings.Builder
		b.WriteString(head)
		if m := s.member(n); m != nil {
			fmt.Fprintf(&b, "# %s: the %s, with a name and a voice (identity.md). The job is the %s's.\n"+
				"from: %s\ndisplay_name: %q\n", m.Display, m.Role, m.Role, m.Role, m.Display)
		}
		b.WriteString("# Merged over guppi's shipped persona: only what is yours. The identity is the\n" +
			"# account it acts as.\nidentity:\n")
		if s.GitHub() {
			fmt.Fprintf(&b, "  # Its GitHub App: the login (%s-%s[bot] if you name the App so) and the client ID,\n"+
				"  # the key in .keys/<slug>.app.pem. Fill both once the App exists.\n"+
				"  github: {account: \"%s-%s[bot]\"}\n", n, s.Owner, n, s.Owner)
		} else {
			fmt.Fprintf(&b, "  # Its Forgejo machine user, %s by default: make the user, and its token a\n"+
				"  # discobox secret (%s-forgejo).\n  forgejo: {}\n", n, n)
		}
		out["personas/"+n+"/persona.yaml"] = b.String()
	}

	for p, c := range castFiles(s.cast()) {
		out[p] = c
	}
	voice := `<!-- How the operator wants to be spoken to in a session, for a team its conventions.
For example: assume full depth; no preamble; if a premise is wrong, say so first. -->`
	if v := strings.TrimSpace(strings.ReplaceAll(s.Voice, "\r\n", "\n")); v != "" {
		voice = v
	}
	who := s.Name + " (" + s.Operator + ")"
	if s.Name == s.Operator {
		who = s.Operator
	}
	out["personas/_shared/operator.local.md"] = fmt.Sprintf("The operator is %s. Approvers: %s.\n\n%s\n",
		who, strings.Join(s.Approvers, ", "), voice)
	return out
}

// Seeded are the configuration's paths: a directory holding any of them already
// has a configuration, which the starter never writes over.
var Seeded = []string{"personas", "skills", "roles", "portfolios", "forges", "usage.json"}

// Write writes S's files into DIR, which must hold no configuration, with the
// .gitignore GITIGNORE if there is none, and an empty .keys/. It returns the paths
// written, sorted.
func Write(dir string, s Starter, gitignore string) ([]string, error) {
	if err := s.Normalize(); err != nil {
		return nil, err
	}
	for _, p := range Seeded {
		if _, err := os.Lstat(filepath.Join(dir, p)); err == nil {
			return nil, fmt.Errorf("%s already has %s; the starter writes only into a directory without a configuration", dir, p)
		}
	}
	files := s.Files()
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil { //nolint:gosec // configuration
			return nil, err
		}
		if err := os.WriteFile(full, []byte(files[p]), 0o644); err != nil { //nolint:gosec // configuration, no secrets
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".keys"), 0o700); err != nil {
		return nil, err
	}
	gi := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(gi); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(gi, []byte(gitignore), 0o644); err != nil { //nolint:gosec // not a secret
			return nil, err
		}
		paths = append(paths, ".gitignore")
	}
	return paths, nil
}
