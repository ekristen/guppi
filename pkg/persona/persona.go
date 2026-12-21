// The persona compiler turns persona sources (personas/<name>/persona.yaml plus prose)
// into what a coding harness loads: AGENTS.md / CLAUDE.md, the granted skills,
// a Claude Code settings fragment, an MCP config, and a discobox launch script.
//
//	guppi personas compile            # compile every persona into dist/
//	guppi personas compile bob khan   # compile some
//
// A persona says who an agent is and what it may do; skills say how. The
// compiler never invents capability: credentials and routes are only named
// here, and are enforced by discobox (routes) and the forge (App installation,
// collaborator membership).
package persona

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/defaults"
	"github.com/ekristen/guppi/pkg/forge"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// rolesDir is where the hand-written roles are, and skillsDir the skills, under
// the configuration.
const (
	rolesDir  = "roles"
	skillsDir = "skills"
)

// Defaults of persona.yaml, for what it leaves out.
var (
	// defaultInstructions are a persona's own prose files, in order: who it is
	// (a character replaces a role persona's), the job, how it works, its rules.
	defaultInstructions = []string{"identity.md", "role.md", "soul.md", "rules.md"}
	// optionalInstructions are default instructions a persona may leave out.
	optionalInstructions = []string{"role.md"}
	// implicitExtends are the shared fragments every persona extends first.
	implicitExtends = []string{"operator", "pipeline"}
)

// defaultHarness is the harness a persona runs on when it names none: guppi's
// default, said here rather than left to discobox's.
const defaultHarness = "claude-code"

// parsePersona reads personas/NAME/persona.yaml under ROOT and fills what it
// leaves out: its name (the directory's; a name: that differs is an error), its
// instructions, the implicit fragments ahead of its extends, the harness, and a
// Forgejo identity's account (the persona's name). Identities' hosts and secrets
// are fillIdentities'.
func parsePersona(root, name string) (*persona, error) {
	p := &persona{dir: filepath.Join(root, "personas", name)}
	if err := readYAML(filepath.Join(p.dir, "persona.yaml"), p); err != nil {
		return nil, err
	}
	if p.Name != "" && p.Name != name {
		return nil, fmt.Errorf("personas/%s/persona.yaml: name %q does not match the directory", name, p.Name)
	}
	p.Name = name
	if p.Instructions == nil {
		p.Instructions = append([]string(nil), defaultInstructions...)
	}
	p.Extends = withImplicit(p.Extends)
	if p.Harness == "" {
		p.Harness = defaultHarness
	}
	if id := p.Identity["forgejo"]; id != nil && id.Account == "" {
		id.Account = name
	}
	for kind, id := range p.Identity {
		if id == nil {
			continue
		}
		if fr, ok := p.ForgeRoles[kind]; ok {
			if id.Role == "" {
				id.Role = fr.Role
			}
			if id.AltRoles == nil {
				id.AltRoles = fr.AltRoles
			}
		}
	}
	return p, nil
}

// withImplicit is EXTENDS with implicitExtends ahead of it, each fragment once.
func withImplicit(extends []string) []string {
	var out []string
	for _, f := range append(append([]string(nil), implicitExtends...), extends...) {
		if !contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// loadPersona is parsePersona with every identity's host, secret and token
// variable filled in.
func loadPersona(root, name string) (*persona, error) {
	p, err := parsePersona(root, name)
	if err != nil {
		return nil, err
	}
	if err := p.fillIdentities(root); err != nil {
		return nil, err
	}
	p.dropForeignVariants()
	return p, nil
}

// fillIdentities gives each identity the forge's defaults (pkg/forge) for what it
// leaves out: the host of the one forge of its kind under ROOT, the secret
// <persona>-<kind>, and the token variable.
func (p *persona) fillIdentities(root string) error {
	for _, kind := range forgeOrder {
		id := p.Identity[kind]
		if id == nil {
			continue
		}
		if id.Host == "" {
			h, err := forge.DefaultHost(root, kind)
			if err != nil {
				return fmt.Errorf("identity.%s: %w", kind, err)
			}
			id.Host = h
		}
		if id.Secret == "" {
			id.Secret = forge.DefaultSecret(p.Name, kind)
		}
		if id.Env == "" {
			id.Env = forge.DefaultTokenEnv(kind)
		}
	}
	return nil
}

type gitAuthor struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

// forgeIdentity is one account on one forge: a GitHub App installation or a
// Forgejo machine user. The secret holds its token; the role narrows it.
type forgeIdentity struct {
	Account string `yaml:"account"` // human-readable: bob1-ekristen-dev[bot], howard-bot
	Host    string `yaml:"host"`    // web host; api host is derived for github
	Secret  string `yaml:"secret"`
	Env     string `yaml:"env"`
	Role    string `yaml:"role"`
	// AltRoles are narrower roles the same identity can be launched with
	// (ROLE=<name> launch.sh …), for a box that does one small job as this
	// account, such as posting one templated reply.
	AltRoles  []string  `yaml:"alt_roles"`
	GitAuthor gitAuthor `yaml:"git_author"`
	// SigningKey is a secret (created --allow-raw) holding an SSH private key,
	// delivered as a file for commit signing. Signing is local; the key is never
	// sent anywhere, and boxes have no SSH egress anyway.
	SigningKey string `yaml:"signing_key"`
	// App is a GitHub identity's App: its client ID (or App ID), the issuer of the
	// JWT guppi mints the account's installation tokens with. The App's private
	// key is .keys/<slug>.app.pem, the slug being Account without its [bot]
	// (github.AppKey).
	App string `yaml:"app,omitempty"`
}

type mcpServer struct {
	URL     string   `yaml:"url"`
	AuthEnv string   `yaml:"auth_env"`
	Tools   []string `yaml:"tools"`
}

type persona struct {
	Name string `yaml:"name"`
	// From is the shipped persona this one starts from (layer.go); the build has
	// applied it, and it says this persona is a character rather than a role.
	From string `yaml:"from"`
	// DisplayName is how prose calls the persona (names.go); its name, capitalized,
	// when unset.
	DisplayName  string   `yaml:"display_name"`
	Description  string   `yaml:"description"`
	Extends      []string `yaml:"extends"`
	Instructions []string `yaml:"instructions"`
	Skills       []string `yaml:"skills"`
	Harness      string   `yaml:"harness"`
	Model        string   `yaml:"model"`
	// EventModels: the model for a launch EVENT, in place of Model (Khan plans on
	// Opus, triages on Sonnet). launch.sh takes MODEL and allows only these and Model.
	EventModels map[string]string         `yaml:"event_models"`
	Identity    map[string]*forgeIdentity `yaml:"identity"` // keyed by forge: github, forgejo
	MCP         map[string]mcpServer      `yaml:"mcp"`
	// Variants are narrower personas for some of the identity's alt_roles, by role:
	// see variants.go.
	Variants map[string]variantSpec `yaml:"variants"`
	// ForgeRoles are the roles an identity on each forge holds when it names none:
	// the job's, where the identity is the operator's. The build fills them in.
	ForgeRoles map[string]forgeRole `yaml:"forge_roles"`

	dir        string
	variant    string // the role this is the variant for; empty for the persona itself
	portfolios string // the generated Portfolios section
	projects   []*project
	kinds      map[string]string // project role kind -> "1" when held (deliver, review)
	vals       map[string]string // placeholder values for the persona's prose (names.go)
}

// forgeRole is the role, and alternates, of a persona's identity on one forge.
type forgeRole struct {
	Role     string   `yaml:"role"`
	AltRoles []string `yaml:"alt_roles"`
}

type skillRef struct {
	Name, Description, Dir string
}

var forgeOrder = []string{"github", "forgejo"}

// Compile compiles the named personas (every one when names is
// empty) into dist/, from the configuration in the working directory, and says
// what it compiled on out.
func Compile(out io.Writer, names []string) error {
	if len(names) == 0 {
		entries, err := os.ReadDir("personas")
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), "_") {
				names = append(names, e.Name())
			}
		}
	}
	pfs, order, err := portfolios()
	if err != nil {
		return err
	}
	projects, err := allProjects(pfs, order)
	if err != nil {
		return err
	}
	if err := generateProjectRoles(rolesDir, projects); err != nil {
		return err
	}
	display := displayNames()
	var errs []error
	for _, name := range names {
		if err := compile(name, projects, pfs, order, display); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		fmt.Fprintf(out, "compiled %s -> dist/%s\n", name, name)
	}
	return errors.Join(errs...)
}

func (p *persona) forges() []string {
	var out []string
	for _, f := range forgeOrder {
		if p.Identity[f] != nil {
			out = append(out, f)
		}
	}
	return out
}

func compile(name string, projects map[string]*project, pfs map[string]*portfolio.Portfolio,
	order []string, display map[string]displayName) error {
	pp, err := parsePersona(".", name)
	if err != nil {
		return err
	}
	p := *pp
	for ev, m := range p.EventModels {
		if !eventRe.MatchString(ev) || !modelRe.MatchString(m) {
			return fmt.Errorf("event_models: %q: %q is not an event word and a model id", ev, m)
		}
		if p.Model == "" {
			return fmt.Errorf("event_models needs model, the default")
		}
	}
	for kind := range p.Identity {
		if !contains(forgeOrder, kind) {
			return fmt.Errorf("identity.%s: unknown forge (want one of %v)", kind, forgeOrder)
		}
	}
	for _, forge := range p.forges() {
		if id := p.Identity[forge]; id.Role == "" && len(id.AltRoles) > 0 {
			return fmt.Errorf("identity.%s: alt_roles without a role", forge)
		}
	}
	if err := p.fillIdentities("."); err != nil {
		return err
	}
	p.dropForeignVariants()
	if problems := p.checkVariants(); len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}

	member, pm := memberships(pfs, order, name)
	p.vals = placeholderValues(name, pfs, order, member, display)
	var policies, trusted []autonomyPolicy
	byName := map[string]autonomyPolicy{}
	for _, n := range member {
		pol, err := loadPolicy(n, pfs[n].Owner)
		if err != nil {
			return err
		}
		trusted = append(trusted, pol)
		byName[n] = pol
		if contains(pm, n) {
			policies = append(policies, pol)
		}
	}
	held, err := heldPortfolios(&p, pfs, member)
	if err != nil {
		return err
	}

	// Each variant is a persona of its own, on its role's forge only.
	for _, role := range sortedVariants(p.Variants) {
		v := p.asVariant(role)
		forge := v.forges()[0]
		on := heldOn(held, forge)
		vheld := map[string]heldPortfolio{}
		for _, n := range on {
			vheld[n] = held[n]
		}
		v.portfolios = portfolioContext(pfs, on, byName)
		if err := emit(v, filepath.Join("dist", name+variantSep+role), onForge(policies, on),
			onForge(trusted, on), vheld); err != nil {
			return fmt.Errorf("variant %s: %w", role, err)
		}
	}

	// The base persona launches every other role; a variant's role launches the
	// variant (launch.sh hands over to it).
	p = p.withoutVariantRoles()
	p.portfolios = portfolioContext(pfs, member, byName)

	// A persona works a project of each portfolio it holds a stage in, when its
	// identity on the forge has a role with a project counterpart.
	p.kinds = map[string]string{}
	pnames := make([]string, 0, len(projects))
	for n := range projects {
		pnames = append(pnames, n)
	}
	sort.Strings(pnames)
	for _, pn := range pnames {
		pr := projects[pn]
		id := p.Identity[pr.Forge]
		if !contains(member, pr.Portfolio) || id == nil || projectKind[id.Role] == "" {
			continue
		}
		p.kinds[projectKind[id.Role]] = "1"
		p.projects = append(p.projects, pr)
	}
	return emit(p, filepath.Join("dist", name), policies, trusted, held)
}

// onForge is the policies of POLS for the portfolios in ON.
func onForge(pols []autonomyPolicy, on []string) []autonomyPolicy {
	var out []autonomyPolicy
	for _, pol := range pols {
		if contains(on, pol.Name) {
			out = append(out, pol)
		}
	}
	return out
}

// emit writes persona P, compiled, into OUT: its document, skills, roles for the
// portfolios it holds (HELD), launch script and settings.
func emit(p persona, out string, policies, trusted []autonomyPolicy, held map[string]heldPortfolio) error {
	skills, err := resolveSkills([]string{skillsDir}, p.Skills)
	if err != nil {
		return err
	}
	doc, err := render(p, skills, policies, trusted)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	skillsOut := filepath.Join(out, "skills")
	var roster []byte
	for _, s := range skills {
		if err := copySkill(s.Dir, filepath.Join(skillsOut, s.Name), p.vals); err != nil {
			return err
		}
		if needsRoster(s) {
			if roster, err = rosterEnv(p); err != nil {
				return err
			}
		}
	}

	// Each role is rendered for each portfolio the persona holds a stage in, so
	// launch.sh is self-contained and a box gets only its portfolio's owner; the
	// roles' other parameters decide what the launch fills in.
	files := map[string][]byte{}
	roleFiles, roleParams, err := portfolioRoles(&p, held)
	if err != nil {
		return err
	}
	for path, data := range roleFiles {
		files[filepath.Join(out, path)] = data
	}
	files[filepath.Join(out, manifestFile)] = mustJSON(held)

	for _, pr := range p.projects {
		kind := projectKind[p.Identity[pr.Forge].Role]
		src := filepath.Join(rolesDir, "projects", pr.Name)
		matches, _ := filepath.Glob(filepath.Join(src, kind+"*.json"))
		for _, m := range matches {
			data, err := os.ReadFile(m)
			if err != nil {
				return err
			}
			files[filepath.Join(out, "roles", "projects", pr.Name, filepath.Base(m))] = data
		}
	}

	// The persona also ships as a skill: discobox installs --skills into
	// ~/.claude/skills and ~/.agents/skills, which is the one place a box
	// reliably receives files from us today (it does not inject AGENTS.md).
	personaSkill := filepath.Join(skillsOut, "persona")
	files[filepath.Join(out, "AGENTS.md")] = doc
	files[filepath.Join(out, "CLAUDE.md")] = doc
	files[filepath.Join(personaSkill, "PERSONA.md")] = doc
	files[filepath.Join(personaSkill, "SKILL.md")] = personaSkillDoc(p)
	files[filepath.Join(out, "claude-settings.json")] = mustJSON(claudeSettings(p))
	files[filepath.Join(out, "launch.sh")] = []byte(launchScript(p, held, roleParams))
	if roster != nil {
		files[filepath.Join(skillsOut, rosterSkill, "roster.env")] = roster
	}
	if len(p.MCP) > 0 {
		files[filepath.Join(out, "mcp.json")] = mustJSON(mcpConfig(p))
	}
	for path, data := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if strings.HasSuffix(path, ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			return err
		}
	}
	return nil
}

func render(p persona, skills []skillRef, policies, trusted []autonomyPolicy) ([]byte, error) {
	var b bytes.Buffer
	desc, err := renderNames(p.Description, p.vals)
	if err != nil {
		return nil, fmt.Errorf("description: %w", err)
	}
	fmt.Fprintf(&b, "<!-- Generated by guppi from personas/%s. Edit the source, not this file. -->\n\n", p.Name)
	if p.variant != "" {
		fmt.Fprintf(&b, "# Persona: %s, as %s\n\n%s\n\nThis box is launched with the `%s` role, for that "+
			"one job; what follows is all of the persona it needs.\n\n", p.Name, p.variant, desc, p.variant)
	} else {
		fmt.Fprintf(&b, "# Persona: %s\n\n%s\n\n", p.Name, desc)
	}

	// Each fragment, then the configuration's addition to it; the persona's own
	// files, then its addition (local.md, or local@<role>.md for a variant).
	for _, frag := range p.Extends {
		if frag == "user" {
			return nil, fmt.Errorf("%s: extends user, which is now the operator fragment: extend operator", p.Name)
		}
		if err := appendFile(&b, filepath.Join("personas", "_shared", frag+".md"), p.vals); err != nil {
			return nil, err
		}
		if err := appendLocal(&b, filepath.Join("personas", "_shared", frag+localSuffix), p.vals); err != nil {
			return nil, err
		}
	}
	for _, f := range p.Instructions {
		path := filepath.Join(p.dir, f)
		if contains(optionalInstructions, f) && !exists(path) {
			continue
		}
		if err := appendFile(&b, path, p.vals); err != nil {
			return nil, err
		}
	}
	if err := appendLocal(&b, filepath.Join(p.dir, p.localFile()), p.vals); err != nil {
		return nil, err
	}

	b.WriteString("# Operating context (generated)\n\n")
	forges := p.forges()
	if len(forges) == 0 {
		b.WriteString("You hold no forge credential. You cannot read private repositories, push, comment,\n")
		b.WriteString("or open anything on GitHub or Forgejo. Your output is your report.\n\n")
	}
	if len(forges) > 1 {
		b.WriteString("A box is launched for one forge, and only that forge's identity is bound. The other\n")
		b.WriteString("token variable will be empty. A task on the other forge needs its own box.\n\n")
	}
	for _, forge := range forges {
		id := p.Identity[forge]
		fmt.Fprintf(&b, "## %s\n\n", forgeTitle(forge))
		fmt.Fprintf(&b, "You act on %s (`%s`) as **%s**. Your token is in `$%s`: a placeholder the\n",
			forgeTitle(forge), id.Host, id.Account, id.Env)
		b.WriteString("sandbox proxy swaps for the real credential, only on the routes your role allows.\n")
		fmt.Fprintf(&b, "Your role is `%s`. A refusal is the boundary working: report it, never route around it.\n\n", id.Role)
		if forge == "forgejo" {
			fmt.Fprintf(&b, "Forgejo API: `https://%s/api/v1`, header `Authorization: token $%s`.\n", id.Host, id.Env)
			fmt.Fprintf(&b, "Git: HTTPS only, user `%s`, password `$%s`. Sandboxes have no SSH egress.\n\n",
				strings.TrimSuffix(id.Account, "[bot]"), id.Env)
		}
		if id.GitAuthor.Name != "" {
			fmt.Fprintf(&b, "Commit as:\n\n```sh\ngit config user.name %q\ngit config user.email %q\n",
				id.GitAuthor.Name, id.GitAuthor.Email)
			if id.SigningKey != "" {
				// The key is bound after the box starts (launch.sh), so the harness's
				// environment may predate it; the file's path is fixed.
				b.WriteString("git config gpg.format ssh\ngit config user.signingkey \"${GIT_SIGNING_KEY:-/run/discobox/raw-secrets/GIT_SIGNING_KEY}\"\ngit config commit.gpgsign true\n")
			}
			b.WriteString("```\n\n")
		}
	}
	b.WriteString(p.portfolios)
	b.WriteString(projectContext(p.projects, p.kinds))
	b.WriteString(trustContext(trusted))
	b.WriteString(policyContext(policies))
	if len(skills) > 0 {
		b.WriteString("## Skills\n\nSkills you hold (procedure, loaded on demand; they grant nothing):\n\n")
		for _, s := range skills {
			d, err := renderNames(s.Description, p.vals)
			if err != nil {
				return nil, fmt.Errorf("skills/%s: %w", s.Name, err)
			}
			fmt.Fprintf(&b, "- `%s`: %s\n", s.Name, d)
		}
		b.WriteString("\nIf a task needs a skill you do not hold, it is not your task: say whose it is.\n")
	}
	return b.Bytes(), nil
}

func forgeTitle(f string) string {
	switch f {
	case "github":
		return "GitHub"
	case "forgejo":
		return "Forgejo"
	}
	return f
}

func personaSkillDoc(p persona) []byte {
	return []byte(fmt.Sprintf(`---
name: persona
description: Who you are (%s) and the rules you work by. Read PERSONA.md in this directory at the start of every session and after every compaction, before any other work.
---

Read `+"`PERSONA.md`"+` beside this file now, in full, and follow it for the rest
of the session. It takes precedence over any other skill on who you are and what
you may do; the repository's own AGENTS.md / CLAUDE.md still governs how that
repository is built and tested.
`, p.Name))
}

// claudeSettings is merged into the persona's harness config. The SessionStart
// hook re-injects the persona on startup, resume, clear, compaction and fork,
// so the identity survives a long session, which a one-time skill read does
// not. Attribution is off: the bot is the author, not Claude.
func claudeSettings(p persona) map[string]any {
	hook := map[string]any{
		"type":    "command",
		"command": `cat "$HOME/.claude/skills/persona/PERSONA.md"`,
	}
	s := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{map[string]any{
				"matcher": "startup|resume|clear|compact|fork",
				"hooks":   []any{hook},
			}},
		},
		"attribution":               map[string]any{"commit": "", "pr": "", "sessionUrl": false},
		"disableClaudeAiConnectors": true,
	}
	if p.Model != "" {
		s["model"] = p.Model
	}
	return s
}

func mcpConfig(p persona) map[string]any {
	servers := map[string]any{}
	names := make([]string, 0, len(p.MCP))
	for n := range p.MCP {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		m := p.MCP[n]
		srv := map[string]any{"type": "http", "url": m.URL}
		if m.AuthEnv != "" {
			srv["headers"] = map[string]string{"Authorization": "Bearer ${" + m.AuthEnv + "}"}
		}
		servers[n] = srv
	}
	return map[string]any{"mcpServers": servers}
}

// launchScript starts a box as this persona on one forge, either for one
// repository (a parameterized role narrowed to it) or for a project (a
// generated role over all its repositories, pushing only where asked).
func launchScript(p persona, held map[string]heldPortfolio, roleParams map[string][]string) string {
	forges := p.forges()
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\n")
	fmt.Fprintf(&b, "# Launch a discobox as persona %q. Generated by guppi.\n", p.unit())
	b.WriteString("# usage: [FORGE=github|forgejo] [PORTFOLIO=<name>] [NO_SOURCE=1] launch.sh OWNER REPO [REF] [PROMPT...]\n")
	b.WriteString("#   PORTFOLIO picks the role compiled for that portfolio (OWNER must be its owner);\n")
	b.WriteString("#   left out, the one portfolio this persona holds a stage in on the forge.\n")
	b.WriteString("#   GIT_CREDENTIALS=lend|local|ask (default ask): how a private source's first pull\n")
	b.WriteString("#   gets a credential; lend and local both use the launching user's git login.\n")
	b.WriteString("#   ITEM=owner/repo#N tags the box item=ITEM, so claude-usage can add up a run;\n")
	b.WriteString("#   STAGE=<word> (repro, implement, review, qa, merge, pm) tags it stage=STAGE.\n")
	if len(p.projects) > 0 {
		b.WriteString("#        PROJECT=<name> [WRITE=repo,repo] [NO_SOURCE=1] launch.sh REPO [REF] [PROMPT...]\n")
		b.WriteString("#   REPO is the box's source; WRITE (default REPO) is where it may push.\n")
		names := make([]string, len(p.projects))
		for i, pr := range p.projects {
			names[i] = pr.Name
		}
		fmt.Fprintf(&b, "#   projects: %s\n", strings.Join(names, ", "))
	}
	b.WriteString("set -euo pipefail\n")
	b.WriteString(`here=$(cd "$(dirname "$0")" && pwd)` + "\n")
	for _, role := range sortedVariants(p.Variants) {
		// The role's own persona: a variant, compiled beside this one.
		fmt.Fprintf(&b, "[[ ${ROLE:-} == %s ]] && exec \"$here/../%s%s%s/launch.sh\" \"$@\"\n", role, p.Name, variantSep, role)
	}
	b.WriteString(`cd "$here"   # discobox resolves policy paths from the working directory` + "\n")
	def := "none"
	if len(forges) > 0 {
		def = forges[0]
	}
	fmt.Fprintf(&b, "forge=${FORGE:-%s}\n", def)
	b.WriteString("policy=\ncontext=\n")
	b.WriteString(`if [[ -n "${PROJECT:-}" ]]; then` + "\n")
	b.WriteString(`  repo=${1:?repo}; ref=${2:-main}; shift $(( $# < 2 ? $# : 2 ))` + "\n")
	b.WriteString("  case $PROJECT in\n")
	for _, pr := range p.projects {
		kind := projectKind[p.Identity[pr.Forge].Role]
		fmt.Fprintf(&b, "    %s) forge=%s; owner=%s; repos=\" %s \"; kind=%s; max=%d ;;\n",
			pr.Name, pr.Forge, pr.Owner, strings.Join(pr.repoNames(), " "), kind, pr.MaxWrite)
	}
	fmt.Fprintf(&b, "    *) echo \"persona %s has no project $PROJECT\" >&2; exit 2 ;;\n", p.Name)
	b.WriteString("  esac\n")
	b.WriteString(`  [[ $repos == *" $repo "* ]] || { echo "$repo is not in project $PROJECT:$repos" >&2; exit 2; }` + "\n")
	b.WriteString(`  if [[ $kind == deliver ]]; then` + "\n")
	b.WriteString(`    write=$(tr ',' '\n' <<<"${WRITE:-$repo}" | sed '/^$/d' | LC_ALL=C sort -u)` + "\n")
	b.WriteString(`    for w in $write; do [[ $repos == *" $w "* ]] || { echo "$w is not in project $PROJECT" >&2; exit 2; }; done` + "\n")
	b.WriteString(`    policy="roles/projects/$PROJECT/deliver.$(paste -sd+ <<<"$write").json"` + "\n")
	b.WriteString(`    [[ -f $policy ]] || { echo "a box may push to at most $max repositories of $PROJECT; split the work" >&2; exit 2; }` + "\n")
	b.WriteString(`    context="Project $PROJECT. You may push and open PRs only in: $(paste -sd' ' <<<"$write"). Read the others."` + "\n")
	b.WriteString("  else\n")
	b.WriteString(`    [[ -z "${WRITE:-}" ]] || { echo "this persona never pushes; drop WRITE" >&2; exit 2; }` + "\n")
	b.WriteString(`    policy="roles/projects/$PROJECT/review.json"` + "\n")
	b.WriteString(`    context="Project $PROJECT. You can read every project repository; you can't push."` + "\n")
	b.WriteString("  fi\n")
	b.WriteString("else\n")
	b.WriteString(`  owner=${1:?owner}; repo=${2:?repo}; ref=${3:-main}; shift $(( $# < 3 ? $# : 3 ))` + "\n")
	b.WriteString("fi\n")
	b.WriteString(`prompt="${*:-Read the persona skill, then wait for instructions.}"` + "\n")
	b.WriteString(`[[ -n "$context" ]] && prompt="$context $prompt"` + "\n")
	b.WriteString("args=(run -d -o json")
	if p.Harness != "" {
		fmt.Fprintf(&b, " -H %s", p.Harness)
	}
	fmt.Fprintf(&b, ` --skills "$here/skills" --tag persona=%s)`+"\n", p.Name)
	// The item a box works for, so a run's usage can be added up across its boxes
	// (docs/usage.md). A tag value is one line with no ",".
	b.WriteString(`if [[ -n ${ITEM:-} ]]; then` + "\n")
	b.WriteString(`  [[ $ITEM =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+#[0-9]+$ ]] || { echo "ITEM must be owner/repo#N, not $ITEM" >&2; exit 2; }` + "\n")
	b.WriteString(`  args+=(--tag "item=$ITEM")` + "\n")
	b.WriteString("fi\n")
	b.WriteString(`if [[ -n ${STAGE:-} ]]; then` + "\n")
	b.WriteString(`  [[ $STAGE =~ ^[a-z][a-z-]*$ ]] || { echo "STAGE must be a lowercase word, not $STAGE" >&2; exit 2; }` + "\n")
	b.WriteString(`  args+=(--tag "stage=$STAGE")` + "\n")
	b.WriteString("fi\n")
	// What a PM box was launched on (triage, backlog, found, …). The dispatcher reads
	// its state from these tags, so it never launches Khan twice on one event.
	b.WriteString(`if [[ -n ${EVENT:-} ]]; then` + "\n")
	b.WriteString(`  [[ $EVENT =~ ^[a-z][a-z-]*$ ]] || { echo "EVENT must be a lowercase word, not $EVENT" >&2; exit 2; }` + "\n")
	b.WriteString(`  args+=(--tag "event=$EVENT")` + "\n")
	b.WriteString("fi\n")
	// claude-settings.json never reaches a box (discobox has no settings slot), so
	// what must hold in every box goes in as environment. claude.ai connectors
	// would hand a box that reads untrusted text the launching account's Drive,
	// Gmail and Calendar, outside every proxy route: they are always off.
	b.WriteString("args+=(-e ENABLE_CLAUDEAI_MCP_SERVERS=false)\n")
	if p.Model != "" && len(p.EventModels) > 0 {
		// The dispatcher picks the model per event (MODEL); only the persona's own
		// models are allowed.
		allowed := []string{p.Model}
		for _, ev := range sortedKeys(p.EventModels) {
			if m := p.EventModels[ev]; !contains(allowed, m) {
				allowed = append(allowed, m)
			}
		}
		fmt.Fprintf(&b, "model=${MODEL:-%s}\n", p.Model)
		fmt.Fprintf(&b, "case $model in\n  %s) ;;\n", strings.Join(allowed, "|"))
		fmt.Fprintf(&b, "  *) echo \"persona %s may not run on $model (allowed: %s)\" >&2; exit 2 ;;\nesac\n",
			p.Name, strings.Join(allowed, " "))
		b.WriteString("args+=(-e \"ANTHROPIC_MODEL=$model\")\n")
	} else if p.Model != "" {
		fmt.Fprintf(&b, "args+=(-e ANTHROPIC_MODEL=%s)\n", p.Model)
	}
	// A private source is pulled with the persona's own secret for the forge,
	// named (--git-credentials=secret:NAME, ADR 26-12-04-512 in the fork-main
	// discobox): the identity the box works as reads its source, and the operator's
	// credential is never lent. GIT_CREDENTIALS overrides it: `ask` for a
	// discobox without the ADR, `lend` for a deliberate run as the operator.
	b.WriteString("pull=\n")
	b.WriteString("signing=\n")
	b.WriteString("case $forge in\n")
	for _, forge := range forges {
		id := p.Identity[forge]
		base := fmt.Sprintf("%s:%s", id.Secret, id.Env)
		// The .git form: every role's git routes are on /OWNER/REPO.git/, and the
		// pool's pull and the box's origin use this URL as it is.
		src := fmt.Sprintf("https://%s/$owner/$repo.git@$ref", id.Host)
		fmt.Fprintf(&b, "  %s)\n", forge)
		fmt.Fprintf(&b, "    if [[ -n $policy ]]; then args+=(--bind \"%s,policy=$policy\")\n", base)
		if id.Role == "" {
			fmt.Fprintf(&b, "    else args+=(--bind %q); fi\n", base)
		} else {
			// The role is the item's portfolio's (PORTFOLIO; the one portfolio the
			// persona holds on this forge when it holds one), and reaches its owner only.
			on := heldOn(held, forge)
			def := ""
			if len(on) == 1 {
				def = on[0]
			}
			fmt.Fprintf(&b, "    else\n      portfolio=${PORTFOLIO:-%s}\n      case $portfolio in\n", def)
			for _, n := range on {
				fmt.Fprintf(&b, "        %s) powner=%s ;;\n", n, held[n].Owner)
			}
			fmt.Fprintf(&b, "        *) echo \"persona %s holds no stage in portfolio '$portfolio' on %s (holds: %s); set PORTFOLIO\" >&2; exit 2 ;;\n",
				p.Name, forge, strings.Join(on, " "))
			b.WriteString("      esac\n")
			b.WriteString(`      [[ $owner == "$powner" ]] || { echo "portfolio $portfolio is owner $powner, not $owner" >&2; exit 2; }` + "\n")
			fmt.Fprintf(&b, "      case ${ROLE:-%s} in\n", id.Role)
			for _, role := range id.roles() {
				bind := fmt.Sprintf("%s,policy=roles/$portfolio/%s.json", base, role)
				for _, param := range roleParams[role] {
					switch param {
					case "repo":
						bind += fmt.Sprintf(",%s=$%s", param, param)
					default:
						up := strings.ToUpper(param)
						bind += fmt.Sprintf(",%s=${%s:?set %s}", param, up, up)
					}
				}
				fmt.Fprintf(&b, "        %s) args+=(--bind %q) ;;\n", role, bind)
			}
			fmt.Fprintf(&b, "        *) echo \"persona %s has no role $ROLE on %s (have: %s)\" >&2; exit 2 ;;\n",
				p.Name, forge, strings.Join(id.roles(), " "))
			b.WriteString("      esac\n    fi\n")
		}
		fmt.Fprintf(&b, "    source=(%q)\n", src)
		fmt.Fprintf(&b, "    pull=secret:%s\n", id.Secret)
		if id.SigningKey != "" {
			fmt.Fprintf(&b, "    signing=%s\n", id.SigningKey)
		}
		b.WriteString("    ;;\n")
	}
	b.WriteString("  none) source=(--no-source) ;;\n")
	b.WriteString("  *) echo \"unknown forge $forge\" >&2; exit 2 ;;\n")
	b.WriteString("esac\n")
	b.WriteString(`[[ -n "${NO_SOURCE:-}" ]] && source=(--no-source)` + "\n")
	b.WriteString(`args+=(--git-credentials "${GIT_CREDENTIALS:-${pull:-ask}}")` + "\n")
	// Under secret:NAME this machine lends and asks nothing, but the client
	// still reads the repository's settings with a local git fetch before the
	// create. With a terminal attached git would prompt for a login and the
	// launch would hang; with prompts off the fetch fails and the client warns
	// and goes on (it treats that failure as "no credential here").
	b.WriteString(`[[ ${GIT_CREDENTIALS:-${pull:-ask}} == secret:* ]] && export GIT_TERMINAL_PROMPT=0` + "\n")
	// The usage gate (docs/usage.md) refuses a new box while the Claude
	// subscription is over its agent budget; exit 3 means "not now, retry later".
	b.WriteString(`usage=${CLAUDE_USAGE:-$here/../../scripts/claude-usage}` + "\n")
	b.WriteString(`if [[ -x $usage ]]; then "$usage" gate --persona ` + p.Name + ` || exit $?` + "\n")
	b.WriteString(`elif [[ ${USAGE_GATE:-} != off ]]; then echo "usage gate $usage not found; set CLAUDE_USAGE or USAGE_GATE=off" >&2; exit 3; fi` + "\n")
	b.WriteString(`out=$(discobox "${args[@]}" "${source[@]}" -p "/persona then: $prompt")` + "\n")
	b.WriteString(`id=$(jq -r '.id // .sandbox.id // empty' <<<"$out" 2>/dev/null || true)` + "\n")
	b.WriteString(`echo "${id:-$out}"` + "\n")
	b.WriteString(`if [[ -n "$signing" ]]; then` + "\n")
	b.WriteString(`  if [[ -n "$id" ]]; then discobox secret bind "$signing" "$id" --as GIT_SIGNING_KEY --raw file` + "\n")
	b.WriteString(`  else echo "bind the signing key yourself: discobox secret bind $signing <box> --as GIT_SIGNING_KEY --raw file" >&2; fi` + "\n")
	b.WriteString("fi\n")
	return b.String()
}

func resolveSkills(paths, names []string) ([]skillRef, error) {
	var out []skillRef
	for _, n := range names {
		var found *skillRef
		for _, base := range paths {
			dir := filepath.Join(base, n)
			desc, err := skillDescription(filepath.Join(dir, "SKILL.md"))
			if err == nil {
				found = &skillRef{Name: n, Description: desc, Dir: dir}
				break
			}
		}
		if found == nil {
			if defaults.FileHash(path.Join(skillsDir, n, "SKILL.md")) != "" {
				return nil, fmt.Errorf("skill %q not found in %v: guppi ships it, and skills/%s doesn't keep it "+
					"(keep it, or take it out of the persona's skills)", n, paths, ShippedSkillsFile)
			}
			return nil, fmt.Errorf("skill %q not found in %v", n, paths)
		}
		out = append(out, *found)
	}
	return out, nil
}

// skillDescription reads the frontmatter description, trimmed to a sentence.
func skillDescription(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var fm bytes.Buffer
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	inFM := false
	for sc.Scan() {
		line := sc.Text()
		if line == "---" {
			if inFM {
				break
			}
			inFM = true
			continue
		}
		if inFM {
			fm.WriteString(line + "\n")
		}
	}
	var meta struct {
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal(fm.Bytes(), &meta); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	d := strings.Join(strings.Fields(meta.Description), " ")
	if i := strings.Index(d, ". "); i > 0 {
		d = d[:i+1]
	}
	return d, nil
}

// appendLocal appends the configuration's addition at PATH, when there is one.
func appendLocal(b *bytes.Buffer, path string, vals map[string]string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return appendFile(b, path, vals)
}

// appendFile appends the prose at PATH with its placeholders filled from VALS.
func appendFile(b *bytes.Buffer, path string, vals map[string]string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text, err := renderNames(string(bytes.TrimSpace(data)), vals)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	b.WriteString(text)
	b.WriteString("\n\n")
	return nil
}

// localFile is the name of P's addition in its directory: local.md, or
// local@<role>.md for its variant for ROLE.
func (p *persona) localFile() string {
	if p.variant == "" {
		return localFile
	}
	return "local" + variantSep + p.variant + ".md"
}

// copySkill copies skill directory SRC to DST with the placeholders of its
// Markdown files filled from VALS.
func copySkill(src, dst string, vals map[string]string) error {
	if err := copyDir(src, dst); err != nil {
		return err
	}
	return filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text, err := renderNames(string(data), vals)
		if err != nil {
			rel, _ := filepath.Rel(filepath.Dir(src), filepath.Join(src, strings.TrimPrefix(path, dst)))
			return fmt.Errorf("skills/%s: %w", rel, err)
		}
		return os.WriteFile(path, []byte(text), 0o644) //nolint:gosec // compiled output
	})
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// readYAMLLoose reads PATH into V, ignoring keys V doesn't have.
func readYAMLLoose(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(data, v)
}

func readYAML(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func mustJSON(v any) []byte {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(data, '\n')
}

var (
	eventRe = regexp.MustCompile(`^[a-z][a-z-]*$`)
	modelRe = regexp.MustCompile(`^claude-[a-z0-9.-]+$`)
)

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// roles is the identity's primary role followed by its alternates.
func (id *forgeIdentity) roles() []string {
	if id.Role == "" {
		return nil
	}
	return append([]string{id.Role}, id.AltRoles...)
}
