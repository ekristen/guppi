// Package portfolio reads portfolios/<name>.yaml: where a portfolio's work is (the
// forge, its host, the owner and the inbox repository), the account guppi writes
// as, and which persona holds each stage of the pipeline. The stages themselves,
// their order, and how a verdict is recognized are guppi's protocol, in code; who
// does each one is configuration. The portfolio's policy is its policy: block.
package portfolio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/extend"
	"github.com/ekristen/guppi/pkg/forge"
	"github.com/ekristen/guppi/pkg/notify"
)

// StageNames are the stages guppi's protocol runs, in pipeline order. A portfolio
// names a persona for every one but the merge, which is guppi's own (MergeStage).
var StageNames = []string{"pm", "research", "repro", "implement", "review", "qa", "merge"}

// MergeStage is the stage no persona holds: guppi runs the merge checklist and
// merges as the dispatcher, with no box and no agent.
const MergeStage = "merge"

// Stage is who does one stage in a portfolio.
type Stage struct {
	Persona string `yaml:"persona"`
	// Role is the role the persona's box gets for this stage: one of its identity's
	// role and alt_roles on the portfolio's forge. Empty is the identity's role.
	Role string `yaml:"role,omitempty"`
	// Checkout is derived, never written: Load sets it to whether the stage's role
	// allows a git fetch (GET …/info/refs on the forge's git host). False: the
	// stage's box never starts in a checkout and is never told to clone (research).
	// A checkout: key in a portfolio file is an error.
	Checkout *bool `yaml:"checkout,omitempty"`
}

// HasCheckout is whether the stage's box may get the repository.
func (s Stage) HasCheckout() bool { return s.Checkout == nil || *s.Checkout }

// New is P as if loaded, for tests: its forge's kind and host, and API, the
// forge's API base URL.
func New(p Portfolio, kind, host, api string) *Portfolio {
	p.Kind, p.Host, p.api = kind, host, api
	return &p
}

// Portfolio is portfolios/<name>.yaml.
type Portfolio struct {
	// Name is the file's name; a name: key, when the file has one, must say the same.
	Name       string `yaml:"name"`
	Forge      string `yaml:"forge"`      // a forge: forges/<forge>.yaml
	Owner      string `yaml:"owner"`      // the organization every dispatched repository is in
	Inbox      string `yaml:"inbox"`      // the repository the dispatcher's own records go in
	Dispatcher string `yaml:"dispatcher"` // who guppi writes as: .keys/<kind>-<dispatcher>-token
	// DispatcherAccount is the dispatcher's login on the forge, when it is not
	// Dispatcher: a GitHub App's, such as guppi-alice-dev[bot].
	DispatcherAccount string `yaml:"dispatcher_account,omitempty"`
	// DispatcherApp is the dispatcher's GitHub App, on a GitHub forge: its client
	// ID (or App ID). Its private key is .keys/<slug>.app.pem, the slug being
	// DispatcherAccount without its [bot] (github.AppKey).
	DispatcherApp string `yaml:"dispatcher_app,omitempty"`
	// Operator is who decides on the portfolio's items (authorizes, merges,
	// answers decisions): a person or a team. In YAML either a handle ("@alice",
	// a team of one) or {name, handle, approvers, reviewers}: see Operator.
	Operator Operator `yaml:"operator,omitempty"`
	// PrivateNotes opens each item's run record in the inbox at its first launch,
	// as the item's private notes, and names it in every launch prompt; the stage
	// roles take it as their inbox and notes parameters.
	PrivateNotes bool `yaml:"private_notes,omitempty"`
	// Notify is where guppi tells the operator what the forge can't: see pkg/notify.
	Notify *notify.Config   `yaml:"notify,omitempty"`
	Stages map[string]Stage `yaml:"stages"`
	// Extends names a file in portfolios/ (relative to this one) that this one is
	// read over: see pkg/extend. The file is no portfolio.
	Extends string `yaml:"extends,omitempty"`
	// Policy is the portfolio's autonomy policy, read by pkg/policy, not here.
	Policy yaml.Node `yaml:"policy"`
	// Projects are sets of the portfolio's repositories worked as one, by name:
	// on its forge, under its owner.
	Projects map[string]Project `yaml:"projects,omitempty"`
	// Repos is what boxes launched on one of the portfolio's repositories get
	// beyond their persona's and stage's, by repository name.
	Repos map[string]RepoSettings `yaml:"repos,omitempty"`

	// Kind and Host are the forge's (forges/<forge>.yaml): its kind, which is the
	// key of the identity personas hold on it, and its web host.
	Kind string `yaml:"-"`
	Host string `yaml:"-"`

	// Accounts is every persona with an identity on this forge, by persona name,
	// and its login there: who counts as the roster rather than a person.
	Accounts map[string]string `yaml:"-"`

	// Apps is the GitHub App each account calls as, by name (the dispatcher's
	// included): its client ID or App ID. An account with none uses a token file.
	Apps map[string]string `yaml:"-"`

	// Secrets is the discobox secret each persona's boxes hold for this forge, by
	// name: where guppi writes a fresh App token before it launches one.
	Secrets map[string]string `yaml:"-"`

	// SigningKeys is the discobox secret holding each persona's commit signing
	// key on this forge, by name, for the personas that sign.
	SigningKeys map[string]string `yaml:"-"`

	// Names is what each persona's persona.yaml says prose calls it, by name:
	// its display_name, and the shipped persona it starts from (a character
	// rather than a role). pkg/persona.ProseName turns it into the name.
	Names map[string]PersonaName `yaml:"-"`

	api string

	stageRoles map[string]string // stage -> the role its box gets: the stage's, else the identity's
}

// StageRole is the role STAGE's box gets: the stage's role, else its persona's
// identity role on the forge.
func (p *Portfolio) StageRole(stage string) string { return p.stageRoles[stage] }

// Dir is where portfolios live under the configuration.
const Dir = "portfolios"

// Operator is who decides: one person, or a team whose approvers each may.
//
//	operator: "@alice"              # a team of one
//	operator:
//	  name: Platform team           # what a session calls them
//	  handle: "@acme/platform"      # how posted text refers to whoever decides
//	  approvers: [alice, bob]       # logins whose comment, label or review counts as a decision
//	  reviewers: [alice]            # whose review a PR waiting on a person's merge requests
type Operator struct {
	Name      string   `yaml:"name,omitempty"`
	Handle    string   `yaml:"handle,omitempty"`
	Approvers []string `yaml:"approvers,omitempty"`
	Reviewers []string `yaml:"reviewers,omitempty"`
}

// UnmarshalYAML takes the string form (a handle) or the mapping.
func (o *Operator) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*o = Operator{Handle: strings.TrimSpace(n.Value)}
		return nil
	}
	type plain Operator
	var v plain
	if err := n.Decode(&v); err != nil {
		return fmt.Errorf("operator: a handle (\"@alice\") or {name, handle, approvers, reviewers}: %w", err)
	}
	*o = Operator(v)
	return nil
}

// IsZero lets omitempty leave out an unset operator.
func (o Operator) IsZero() bool {
	return o.Name == "" && o.Handle == "" && len(o.Approvers) == 0 && len(o.Reviewers) == 0
}

// handleLogin is the login a handle mentions when it names one user ("@alice"),
// else "": "@org/team" is a team, and words are no login.
func handleLogin(h string) string {
	l, ok := strings.CutPrefix(h, "@")
	if !ok || l == "" || strings.ContainsAny(l, "/ ") {
		return ""
	}
	return l
}

// OperatorHandle is how text posted on the forge refers to the person who
// decides: the portfolio's operator handle, else a mention of HUMANREVIEWER (the
// policy's human_reviewer), else "the operator". P may be nil.
func (p *Portfolio) OperatorHandle(humanReviewer string) string {
	switch {
	case p != nil && p.Operator.Handle != "":
		return p.Operator.Handle
	case humanReviewer != "":
		return "@" + humanReviewer
	}
	return "the operator"
}

// Approvers are the logins whose decision counts: operator.approvers; else the
// policy's human_reviewer (HUMANREVIEWER), as before teams; else the login the
// handle mentions. Empty: no one's, and nothing waits on a decision being read.
// P may be nil.
func (p *Portfolio) Approvers(humanReviewer string) []string {
	switch {
	case p != nil && len(p.Operator.Approvers) > 0:
		return p.Operator.Approvers
	case humanReviewer != "":
		return []string{humanReviewer}
	case p != nil && handleLogin(p.Operator.Handle) != "":
		return []string{handleLogin(p.Operator.Handle)}
	}
	return nil
}

// Reviewers are whose review guppi requests on a PR that waits on a person's
// merge: operator.reviewers, else human_reviewer, else the approvers.
func (p *Portfolio) Reviewers(humanReviewer string) []string {
	switch {
	case p != nil && len(p.Operator.Reviewers) > 0:
		return p.Operator.Reviewers
	case humanReviewer != "":
		return []string{humanReviewer}
	}
	return p.Approvers("")
}

// IsApprover is whether LOGIN's decision counts (see Approvers).
func (p *Portfolio) IsApprover(humanReviewer, login string) bool {
	if login == "" {
		return false
	}
	for _, a := range p.Approvers(humanReviewer) {
		if a == login {
			return true
		}
	}
	return false
}

// Path is portfolio NAME's file under ROOT.
func Path(root, name string) string { return filepath.Join(root, Dir, name+".yaml") }

// API is the forge's API base URL.
func (p *Portfolio) API() string { return p.api }

// Logins is every login of the roster on the forge, and the name the protocol
// knows it by: each persona's account, and the dispatcher's.
func (p *Portfolio) Logins() map[string]string {
	out := map[string]string{p.dispatcherLogin(): p.Dispatcher}
	for name, login := range p.Accounts {
		out[login] = name
	}
	return out
}

// Login is NAME's login on the forge: the dispatcher's, or a persona's account.
func (p *Portfolio) Login(name string) string {
	if name == p.Dispatcher {
		return p.dispatcherLogin()
	}
	if l, ok := p.Accounts[name]; ok {
		return l
	}
	return name
}

func (p *Portfolio) dispatcherLogin() string {
	if p.DispatcherAccount != "" {
		return p.DispatcherAccount
	}
	return p.Dispatcher
}

// Who is the persona that holds STAGE.
func (p *Portfolio) Who(stage string) string {
	if stage == MergeStage {
		return p.Dispatcher
	}
	return p.Stages[stage].Persona
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Load reads and checks portfolio NAME under ROOT, against the personas there.
func Load(root, name string) (*Portfolio, error) {
	p, problems := load(root, name)
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s: %s", filepath.Join(Dir, name+".yaml"), strings.Join(problems, "; "))
	}
	return p, nil
}

// Names is every portfolio under ROOT, sorted: each portfolios/*.yaml that no
// other one extends.
func Names(root string) ([]string, error) {
	dir := filepath.Join(root, Dir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			files = append(files, e.Name())
		}
	}
	bases, err := extend.Bases(dir, files)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		if !bases[f] {
			out = append(out, strings.TrimSuffix(f, ".yaml"))
		}
	}
	sort.Strings(out)
	return out, nil
}

// Staged is every persona that holds a stage in some portfolio under ROOT, sorted.
// It reads only the stages (merged over the files they extend), never the personas:
// it says which personas there are to build before there are any.
func Staged(root string) ([]string, error) {
	names, err := Names(root)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, name := range names {
		merged, _, err := extend.Read(filepath.Join(root, Dir), Path(root, name))
		if err != nil {
			return nil, err
		}
		var one struct {
			Stages map[string]struct {
				Persona string `yaml:"persona"`
			} `yaml:"stages"`
		}
		if err := merged.Decode(&one); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(Dir, name+".yaml"), err)
		}
		for st, s := range one.Stages {
			if st != MergeStage && s.Persona != "" {
				seen[s.Persona] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// Problems checks every portfolio under ROOT, for `guppi config check`: each
// problem names its file. A configuration with no portfolios has none.
func Problems(root string) []string {
	names, err := Names(root)
	if err != nil {
		return []string{err.Error()}
	}
	var out []string
	for _, name := range names {
		_, problems := load(root, name)
		for _, pr := range problems {
			out = append(out, filepath.Join(Dir, name+".yaml")+": "+pr)
		}
	}
	return out
}

// Project is several of a portfolio's repositories worked as one. A box launched
// for it reads every repository and pushes only to those its launch names, at most
// MaxWrite (1 when unset).
type Project struct {
	// Tracking is the repository whose issues track cross-repository work.
	Tracking string `yaml:"tracking,omitempty"`
	MaxWrite int    `yaml:"max_write,omitempty"`
	Repos    Repos  `yaml:"repos"`
}

// Repo is one of a project's repositories and what it is.
type Repo struct{ Name, About string }

// Repos are a project's repositories, written as a mapping of name to what it is,
// in the order written.
type Repos []Repo

// UnmarshalYAML reads a mapping of repository name to description, keeping order.
func (r *Repos) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: repos is a mapping of name to what the repository is", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		*r = append(*r, Repo{Name: n.Content[i].Value, About: n.Content[i+1].Value})
	}
	return nil
}

// RepoSettings is what a portfolio gives the boxes it launches on one repository.
type RepoSettings struct {
	Grants []Grant `yaml:"grants,omitempty"`
}

// Grant is credentials and environment for one repository's own work, given to
// the boxes of the stages it names: AWS keys for aws-nuke's integration tests,
// say. A grant is the repository's, not the persona's: the same persona on
// another repository gets none of it.
type Grant struct {
	// Stages are the stages whose boxes get it. Never the merge, which has no box.
	Stages []string `yaml:"stages"`
	// Secrets are discobox secrets bound to the box at create, by the variable
	// each is bound as (discobox run --bind SECRET:VAR). The box holds sentinels,
	// as for its forge credential.
	Secrets map[string]string `yaml:"secrets,omitempty"`
	// Env is plain environment: no secret goes here, since it is written into the
	// box's configuration as it stands.
	Env map[string]string `yaml:"env,omitempty"`
}

// Grant is what a box for STAGE on REPO gets from the portfolio's grants: the
// secrets it binds by variable, and environment. Both are nil when there are none.
func (p *Portfolio) Grant(repo, stage string) (secrets, env map[string]string) {
	for _, g := range p.Repos[repo].Grants {
		if !slices.Contains(g.Stages, stage) {
			continue
		}
		for k, v := range g.Secrets {
			if secrets == nil {
				secrets = map[string]string{}
			}
			secrets[k] = v
		}
		for k, v := range g.Env {
			if env == nil {
				env = map[string]string{}
			}
			env[k] = v
		}
	}
	return secrets, env
}

var envNameRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

// grantProblems checks P's repository grants: names that resolve, and no variable a
// launch sets itself or that two grants set differently for one stage.
var loginRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]*$`)

// problems are what is wrong with the operator: approvers and reviewers are
// exact logins, never mentions or teams.
func (o Operator) problems() []string {
	var out []string
	for _, l := range append(append([]string{}, o.Approvers...), o.Reviewers...) {
		if !loginRe.MatchString(l) {
			out = append(out, fmt.Sprintf("operator: %q is not a login (approvers and reviewers are exact logins, no @, no teams)", l))
		}
	}
	return out
}

func (p *Portfolio) grantProblems() []string {
	var out []string
	bad := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	reserved := func(v string) bool {
		return v == forge.DefaultTokenEnv(p.Kind) || v == "ENABLE_CLAUDEAI_MCP_SERVERS" ||
			strings.HasPrefix(v, "ANTHROPIC_") || strings.HasPrefix(v, "CLAUDE_") || strings.HasPrefix(v, "GIT_")
	}
	repos := make([]string, 0, len(p.Repos))
	for r := range p.Repos {
		repos = append(repos, r)
	}
	sort.Strings(repos)
	for _, repo := range repos {
		if !nameRe.MatchString(repo) {
			bad("repos: %q must be a repository name", repo)
		}
		set := map[string]map[string]string{} // stage -> variable -> where it was set
		for i, g := range p.Repos[repo].Grants {
			at := fmt.Sprintf("repos.%s.grants[%d]", repo, i)
			if len(g.Stages) == 0 {
				bad("%s names no stages", at)
			}
			if len(g.Secrets) == 0 && len(g.Env) == 0 {
				bad("%s grants nothing", at)
			}
			vars := map[string]string{}
			for v, sec := range g.Secrets {
				if !nameRe.MatchString(sec) {
					bad("%s: secret %q must be a discobox secret name", at, sec)
				}
				vars[v] = "secret " + sec
			}
			for v, val := range g.Env {
				if _, dup := vars[v]; dup {
					bad("%s: %s is both a secret and env", at, v)
				}
				vars[v] = "env " + val
			}
			for v := range vars {
				if !envNameRe.MatchString(v) {
					bad("%s: %q must be an environment variable name", at, v)
				} else if reserved(v) {
					bad("%s: %s is set by every launch, not a grant", at, v)
				}
			}
			for _, st := range g.Stages {
				if !slices.Contains(StageNames, st) {
					bad("%s: stage %q is not one of guppi's (%s)", at, st, strings.Join(StageNames, ", "))
					continue
				}
				if st == MergeStage {
					bad("%s: the merge stage has no box to grant to", at)
					continue
				}
				if set[st] == nil {
					set[st] = map[string]string{}
				}
				for v, what := range vars {
					if prev, ok := set[st][v]; ok && prev != what {
						bad("%s: %s for stage %s is %s here and %s in another grant", at, v, st, what, prev)
					}
					set[st][v] = what
				}
			}
		}
	}
	return out
}

// ownPolicy are the policy keys only a portfolio's own file sets: whether it runs
// at all is decided where it is read (mode is required there), and paused is the
// line guppi rewrites.
var ownPolicy = []string{"mode", "paused"}

func hasKey(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return true
		}
	}
	return false
}

// Holds is whether a persona holds any stage of P.
func (p *Portfolio) Holds(persona string) bool {
	for _, s := range p.Stages {
		if s.Persona == persona {
			return true
		}
	}
	return false
}

func load(root, name string) (*Portfolio, []string) {
	merged, chain, err := extend.Read(filepath.Join(root, Dir), Path(root, name))
	if err != nil {
		return nil, []string{err.Error()}
	}
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	// Each file on its own, for fields guppi doesn't know, at their own lines.
	for i, f := range chain {
		data, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, []string{err.Error()}
		}
		var one Portfolio
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&one); err != nil {
			return nil, []string{fmt.Sprintf("%s: %v", f.Path, err)}
		}
		for _, st := range StageNames {
			if s, ok := one.Stages[st]; ok && s.Checkout != nil {
				where := ""
				if i > 0 {
					rel, _ := filepath.Rel(root, f.Path)
					where = rel + ": "
				}
				bad("%sstage %s sets checkout, which is derived from its role now (one that allows a git fetch, "+
					"GET …/info/refs, gets a checkout); remove it", where, st)
			}
		}
		if i == 0 {
			continue
		}
		base, _ := filepath.Rel(root, f.Path)
		if one.Name != "" {
			bad("%s sets name: a base file is no portfolio", base)
		}
		for _, k := range ownPolicy {
			if one.Policy.Kind == yaml.MappingNode && hasKey(&one.Policy, k) {
				bad("%s sets policy.%s, which is each portfolio's own", base, k)
			}
		}
	}
	var p Portfolio
	if err := merged.Decode(&p); err != nil {
		return nil, []string{err.Error()}
	}
	var mine Portfolio
	_ = chain[0].Node.Decode(&mine) // checked above
	if mine.Policy.Kind != yaml.MappingNode || !hasKey(&mine.Policy, "mode") {
		bad("policy.mode must be set here, not left to a base")
	}
	if p.Name != "" && p.Name != name {
		bad("name %q does not match the file name", p.Name)
	}
	p.Name = name
	f, err := forge.Load(root, p.Forge)
	if err != nil {
		return nil, append(problems, fmt.Sprintf("forge %q: %v", p.Forge, err))
	}
	p.Kind, p.Host, p.api = f.Kind, f.Host, f.API()
	for field, v := range map[string]string{"owner": p.Owner, "inbox": p.Inbox, "dispatcher": p.Dispatcher} {
		if !nameRe.MatchString(v) {
			bad("%s %q must be an account or repository name", field, v)
		}
	}
	if p.Policy.Kind != yaml.MappingNode {
		bad("needs a policy: block")
	}
	for st := range p.Stages {
		if !slices.Contains(StageNames, st) {
			bad("stage %q is not one of guppi's (%s)", st, strings.Join(StageNames, ", "))
		}
	}
	accounts, ids, pnames, err := identities(root, p.Kind, p.Host)
	if err != nil {
		return nil, append(problems, err.Error())
	}
	p.Accounts, p.Names = accounts, pnames
	p.Apps, p.Secrets, p.SigningKeys = map[string]string{}, map[string]string{}, map[string]string{}
	for name, id := range ids {
		if id.SigningKey != "" {
			p.SigningKeys[name] = id.SigningKey
		}
		if id.App != "" {
			p.Apps[name] = id.App
		}
		if id.Secret != "" {
			p.Secrets[name] = id.Secret
		}
	}
	if p.DispatcherApp != "" {
		p.Apps[p.Dispatcher] = p.DispatcherApp
	}
	if len(p.Apps) > 0 && p.Kind != "github" {
		bad("GitHub Apps (dispatcher_app, an identity's app) on a %s forge", p.Kind)
	}
	if p.DispatcherApp != "" && p.DispatcherAccount == "" {
		bad("dispatcher_app needs dispatcher_account, the App's bot login (its key is .keys/<slug>.app.pem)")
	}
	// The protocol knows the roster by name, and a login by the name it maps to:
	// two names on one login, or a login that is another's name, would be read as
	// the wrong one.
	names := make([]string, 0, len(accounts))
	for name := range accounts {
		names = append(names, name)
	}
	sort.Strings(names)
	byLogin := map[string]string{}
	for _, name := range names {
		if other, ok := byLogin[accounts[name]]; ok {
			bad("personas %s and %s are both %s on %s", other, name, accounts[name], p.Host)
		}
		byLogin[accounts[name]] = name
	}
	if other, ok := byLogin[p.dispatcherLogin()]; ok {
		bad("the dispatcher's login %s is persona %s's", p.dispatcherLogin(), other)
	}
	for _, name := range append(names, p.Dispatcher) {
		if n, ok := byLogin[name]; ok && n != name {
			bad("%s is persona %s's login on %s, and a name in the roster", name, n, p.Host)
		}
	}
	p.stageRoles = map[string]string{}
	if _, ok := p.Stages[MergeStage]; ok {
		bad("stage %s names a persona: the merge is guppi's own, as %s; remove the stage", MergeStage, p.Dispatcher)
	}
	for _, st := range StageNames {
		if st == MergeStage {
			continue
		}
		s, ok := p.Stages[st]
		if !ok {
			bad("stage %s has no persona", st)
			continue
		}
		id, ok := ids[s.Persona]
		if !ok {
			bad("stage %s: persona %q has no %s identity on %s", st, s.Persona, p.Kind, p.Host)
			continue
		}
		if s.Role != "" && s.Role != id.Role && !slices.Contains(id.AltRoles, s.Role) {
			bad("stage %s: %s's %s identity has no role %s (has: %s)", st, s.Persona, p.Kind, s.Role,
				strings.Join(append([]string{id.Role}, id.AltRoles...), " "))
		}
		p.stageRoles[st] = id.Role
		if s.Role != "" {
			p.stageRoles[st] = s.Role
		}
		co := fetches(root, p.stageRoles[st], p.Host)
		s.Checkout = &co
		p.Stages[st] = s
	}
	problems = append(problems, p.grantProblems()...)
	problems = append(problems, p.Operator.problems()...)
	// Two stages one persona holds must agree on the checkout: it is the persona's.
	for _, a := range StageNames {
		for _, b := range StageNames {
			sa, sb := p.Stages[a], p.Stages[b]
			if a < b && sa.Persona != "" && sa.Persona == sb.Persona && sa.HasCheckout() != sb.HasCheckout() {
				bad("stages %s and %s are both %s's but disagree on checkout", a, b, sa.Persona)
			}
		}
	}
	return &p, problems
}

// fetches is whether role ROLE (roles/<role>.json under ROOT) allows a git fetch
// on HOST, the forge's git host: a GET of a smart-HTTP …/info/refs path. An API
// path (/api/…) is none; a role that can't be read allows nothing (config check
// reports it).
func fetches(root, role, host string) bool {
	data, err := os.ReadFile(filepath.Join(root, "roles", role+".json"))
	if err != nil || role == "" {
		return false
	}
	var doc struct {
		Routes []struct {
			Hosts   []string `json:"hosts"`
			Paths   []string `json:"paths"`
			Methods []string `json:"methods"`
			Blocked bool     `json:"blocked"`
		} `json:"routes"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return false
	}
	for _, r := range doc.Routes {
		if r.Blocked || !slices.Contains(r.Hosts, host) || (len(r.Methods) > 0 && !slices.Contains(r.Methods, "GET")) {
			continue
		}
		if r.Paths == nil {
			return true // every path
		}
		for _, path := range r.Paths {
			if strings.HasPrefix(path, "/api/") {
				continue
			}
			if strings.HasSuffix(path, "/info/refs") || strings.HasSuffix(path, "/**") {
				return true
			}
		}
	}
	return false
}

// PersonaName is what a persona.yaml says about how prose calls the persona.
type PersonaName struct {
	Display string // display_name
	From    string // from: the shipped persona it starts from
}

type identity struct {
	Account    string   `yaml:"account"`
	Host       string   `yaml:"host"`
	Role       string   `yaml:"role"`
	AltRoles   []string `yaml:"alt_roles"`
	App        string   `yaml:"app"`
	Secret     string   `yaml:"secret"`
	SigningKey string   `yaml:"signing_key"`
}

// identities is every persona's identity on a forge of KIND at HOST, by persona
// name, and its account, and every persona's PersonaName. An identity that leaves out its host or secret has the
// forge's defaults (forge.DefaultHost, forge.DefaultSecret); a Forgejo one that
// leaves out its account is the persona's name.
func identities(root, kind, host string) (map[string]string, map[string]identity, map[string]PersonaName, error) {
	dirs, err := os.ReadDir(filepath.Join(root, "personas"))
	if err != nil {
		return nil, nil, nil, err
	}
	accounts, ids, names := map[string]string{}, map[string]identity{}, map[string]PersonaName{}
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), "_") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "personas", d.Name(), "persona.yaml"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		var p struct {
			DisplayName string              `yaml:"display_name"`
			From        string              `yaml:"from"`
			Identity    map[string]identity `yaml:"identity"`
		}
		if err := yaml.Unmarshal(data, &p); err != nil {
			return nil, nil, nil, fmt.Errorf("personas/%s/persona.yaml: %w", d.Name(), err)
		}
		names[d.Name()] = PersonaName{Display: p.DisplayName, From: p.From}
		id, ok := p.Identity[kind]
		if !ok {
			continue
		}
		if id.Host == "" {
			id.Host, _ = forge.DefaultHost(root, kind) // none: the persona checks report it
		}
		if id.Secret == "" {
			id.Secret = forge.DefaultSecret(d.Name(), kind)
		}
		if id.Account == "" && kind == "forgejo" {
			id.Account = d.Name() // a Forgejo machine user is named for its persona
		}
		if id.Host == host && id.Account != "" {
			accounts[d.Name()] = id.Account
			ids[d.Name()] = id
		}
	}
	return accounts, ids, names, nil
}
