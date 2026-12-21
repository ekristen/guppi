package persona

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// LaunchInput is one launch of a persona's box: what launch.sh took as arguments and
// environment. Project launches (PROJECT, WRITE) are not here: guppi doesn't make
// them, and dist/<persona>/launch.sh still does.
type LaunchInput struct {
	Forge        string // github, forgejo or none; the persona's first forge when empty
	Owner, Repo  string
	Ref          string // main when empty
	Prompt       string // "Read the persona skill, then wait for instructions." when empty
	Item         string // owner/repo#N: tags the box item=
	Stage, Event string // lowercase words: tag the box stage= and event=
	Model        string // one of the persona's model and event_models; its model when empty
	Role         string // one of the identity's role and alt_roles; its role when empty
	// Portfolio is the item's portfolio, whose compiled role the box gets: one the
	// persona holds a stage in on the forge, with Owner its owner. Empty is the one
	// such portfolio, when there is one.
	Portfolio      string
	Issue          string // the issue a role's `issue` parameter takes (research)
	Inbox, Notes   string // the portfolio's inbox and the item's private notes issue in it: a role's `inbox` and `notes`
	NoSource       bool   // no checkout
	GitCredentials string // overrides secret:<the identity's secret> (ask, lend, local)
	Config         string // the build the box runs (BuildInfo.Tag): tags the box config=
	Guppi          string // the guppi whose shipped files the build layered over: tags the box guppi=
	// Secrets and Env are the portfolio's grants for the repository and stage
	// (portfolio.Grant): discobox secrets bound at create by variable, and plain
	// environment.
	Secrets map[string]string
	Env     map[string]string
}

// Launch is the discobox command for one launch: run Args in Dir (the persona's
// dist/ directory, where the role policies resolve), with Env added. Signing, when
// set, is a secret to bind to the new box as GIT_SIGNING_KEY afterwards.
type Launch struct {
	Dir     string
	Args    []string
	Env     []string
	Signing string
}

var (
	itemRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+#[0-9]+$`)
	wordRe = regexp.MustCompile(`^[a-z][a-z-]*$`)
	envRe  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// LaunchCommand is the discobox command launch.sh would run for persona NAME,
// built from the configuration under ROOT: the same arguments, in the same order,
// from the same directory, so a launch through it and one through launch.sh are
// the same box. DIST/<name>/ must be compiled: its skills and roles are what the
// command names.
func LaunchCommand(root, dist, name string, in LaunchInput) (*Launch, error) {
	p, err := loadPersona(root, name)
	if err != nil {
		return nil, err
	}
	if _, ok := p.Variants[in.Role]; ok {
		v := p.asVariant(in.Role) // the role's own persona, as launch.sh hands over to it
		p = &v
	}
	here := filepath.Join(dist, p.unit())
	if _, err := os.Stat(filepath.Join(here, "skills")); err != nil {
		return nil, fmt.Errorf("persona %s is not compiled (guppi personas compile): %w", name, err)
	}

	forges := p.forges()
	forge := in.Forge
	if forge == "" {
		forge = "none"
		if len(forges) > 0 {
			forge = forges[0]
		}
	}
	if in.Owner == "" || in.Repo == "" {
		return nil, fmt.Errorf("a launch needs an owner and a repo")
	}
	ref := in.Ref
	if ref == "" {
		ref = "main"
	}
	prompt := in.Prompt
	if prompt == "" {
		prompt = "Read the persona skill, then wait for instructions."
	}

	args := []string{"run", "-d", "-o", "json", "-H", p.Harness}
	args = append(args, "--skills", filepath.Join(here, "skills"), "--tag", "persona="+p.Name)
	if in.Item != "" {
		if !itemRe.MatchString(in.Item) {
			return nil, fmt.Errorf("ITEM must be owner/repo#N, not %s", in.Item)
		}
		args = append(args, "--tag", "item="+in.Item)
	}
	if in.Stage != "" {
		if !wordRe.MatchString(in.Stage) {
			return nil, fmt.Errorf("STAGE must be a lowercase word, not %s", in.Stage)
		}
		args = append(args, "--tag", "stage="+in.Stage)
	}
	if in.Event != "" {
		if !wordRe.MatchString(in.Event) {
			return nil, fmt.Errorf("EVENT must be a lowercase word, not %s", in.Event)
		}
		args = append(args, "--tag", "event="+in.Event)
	}
	if in.Config != "" {
		if strings.ContainsFunc(in.Config, func(r rune) bool { return r <= ' ' || r == ',' || r == '=' }) {
			return nil, fmt.Errorf("CONFIG must be a commit, not %q", in.Config)
		}
		args = append(args, "--tag", "config="+in.Config)
	}
	if in.Guppi != "" {
		if strings.ContainsFunc(in.Guppi, func(r rune) bool { return r <= ' ' || r == ',' || r == '=' }) {
			return nil, fmt.Errorf("GUPPI must be a version, not %q", in.Guppi)
		}
		args = append(args, "--tag", "guppi="+in.Guppi)
	}
	// Connectors are always off (launch.sh's comment says why).
	args = append(args, "-e", "ENABLE_CLAUDEAI_MCP_SERVERS=false")
	if p.Model != "" {
		model := p.Model
		if in.Model != "" {
			allowed := []string{p.Model}
			for _, ev := range sortedKeys(p.EventModels) {
				if m := p.EventModels[ev]; !contains(allowed, m) {
					allowed = append(allowed, m)
				}
			}
			if len(p.EventModels) == 0 || !slices.Contains(allowed, in.Model) {
				return nil, fmt.Errorf("persona %s may not run on %s (allowed: %s)", p.Name, in.Model,
					strings.Join(allowed, " "))
			}
			model = in.Model
		}
		args = append(args, "-e", "ANTHROPIC_MODEL="+model)
	} else if in.Model != "" {
		return nil, fmt.Errorf("persona %s has no model to override", p.Name)
	}

	var source []string
	pull, signing := "", ""
	switch {
	case forge == "none":
		source = []string{"--no-source"}
	case p.Identity[forge] != nil:
		id := p.Identity[forge]
		base := id.Secret + ":" + id.Env
		if id.Role == "" {
			if in.Role != "" {
				return nil, fmt.Errorf("persona %s has no role %s on %s (have: )", p.Name, in.Role, forge)
			}
			args = append(args, "--bind", base)
		} else {
			pf, err := launchPortfolio(here, p.Name, forge, in.Portfolio, in.Owner)
			if err != nil {
				return nil, err
			}
			role := in.Role
			if role == "" {
				role = id.Role
			}
			if !slices.Contains(id.roles(), role) {
				return nil, fmt.Errorf("persona %s has no role %s on %s (have: %s)", p.Name, role, forge,
					strings.Join(id.roles(), " "))
			}
			policy := filepath.Join("roles", pf, role+".json")
			params, err := roleParameters(filepath.Join(here, policy))
			if err != nil {
				return nil, fmt.Errorf("role %q: %w", role, err)
			}
			bind := fmt.Sprintf("%s,policy=%s", base, policy)
			for _, param := range params {
				switch param {
				case "repo":
					bind += ",repo=" + in.Repo
				case "issue":
					if in.Issue == "" {
						return nil, fmt.Errorf("role %s needs the issue", role)
					}
					bind += ",issue=" + in.Issue
				case "inbox", "notes":
					v := in.Inbox
					if param == "notes" {
						v = in.Notes
					}
					if v == "" {
						return nil, fmt.Errorf("role %s needs the item's private notes (inbox and notes issue)", role)
					}
					bind += "," + param + "=" + v
				default:
					return nil, fmt.Errorf("role %s takes parameter %s, which a launch can't fill", role, param)
				}
			}
			args = append(args, "--bind", bind)
		}
		source = []string{fmt.Sprintf("https://%s/%s/%s.git@%s", id.Host, in.Owner, in.Repo, ref)}
		pull = "secret:" + id.Secret
		signing = id.SigningKey
	default:
		return nil, fmt.Errorf("unknown forge %s", forge)
	}
	for _, v := range sortedKeys(in.Secrets) {
		if !envRe.MatchString(v) || strings.ContainsAny(in.Secrets[v], ":, ") || in.Secrets[v] == "" {
			return nil, fmt.Errorf("grant %s=%q is not a variable and a secret name", v, in.Secrets[v])
		}
		args = append(args, "--bind", in.Secrets[v]+":"+v)
	}
	for _, v := range sortedKeys(in.Env) {
		if !envRe.MatchString(v) {
			return nil, fmt.Errorf("grant env %q is not a variable name", v)
		}
		args = append(args, "-e", v+"="+in.Env[v])
	}
	if in.NoSource {
		source = []string{"--no-source"}
	}
	creds := in.GitCredentials
	if creds == "" {
		creds = pull
	}
	if creds == "" {
		creds = "ask"
	}
	args = append(args, "--git-credentials", creds)
	var env []string
	if strings.HasPrefix(creds, "secret:") {
		// The client still reads the repository's settings with a local git fetch
		// before the create; with prompts off it fails quietly instead of hanging.
		env = append(env, "GIT_TERMINAL_PROMPT=0")
	}
	args = append(args, source...)
	args = append(args, "-p", "/persona then: "+prompt)
	return &Launch{Dir: here, Args: args, Env: env, Signing: signing}, nil
}

// launchPortfolio is the portfolio whose role a launch of persona NAME (compiled
// in HERE) on FORGE gets: PF, else the one it holds on the forge. The launch's
// OWNER must be that portfolio's: its role reaches no other.
func launchPortfolio(here, name, forge, pf, owner string) (string, error) {
	held, err := readManifest(here)
	if err != nil {
		return "", err
	}
	on := heldOn(held, forge)
	if pf == "" && len(on) == 1 {
		pf = on[0]
	}
	if !slices.Contains(on, pf) {
		return "", fmt.Errorf("persona %s holds no stage in portfolio '%s' on %s (holds: %s); set PORTFOLIO", name, pf,
			forge, strings.Join(on, " "))
	}
	if owner != held[pf].Owner {
		return "", fmt.Errorf("portfolio %s is owner %s, not %s", pf, held[pf].Owner, owner)
	}
	return pf, nil
}

// roleParameters is a role policy's parameter names, sorted.
func roleParameters(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var policy struct {
		Parameters map[string]any `json:"parameters"`
	}
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(policy.Parameters))
	for k := range policy.Parameters {
		out = append(out, k)
	}
	slices.Sort(out)
	return out, nil
}

// BoxID is the box id in `discobox run -o json` output (.id, or .sandbox.id).
func BoxID(out []byte) string {
	var v struct {
		ID      string `json:"id"`
		Sandbox struct {
			ID string `json:"id"`
		} `json:"sandbox"`
	}
	if json.Unmarshal(out, &v) != nil {
		return ""
	}
	if v.ID != "" {
		return v.ID
	}
	return v.Sandbox.ID
}
