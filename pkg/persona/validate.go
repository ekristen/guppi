package persona

// Validate is the structural and invariant checks for personas, skills, roles,
// policies and projects, run in the configuration's directory (the working
// directory).
//
// Prose is not enforcement, so the invariants checked here are the ones that
// live in roles (what the proxy allows) and manifests (which role a persona
// gets), plus the conventions that keep the prose from degrading.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/defaults"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// Report is what Validate found.
type Report struct {
	Errors   []string
	Warnings []string
}

func (r *Report) errf(format string, a ...any) {
	r.Errors = append(r.Errors, fmt.Sprintf(format, a...))
}
func (r *Report) warnf(format string, a ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, a...))
}

// Print writes the report: warnings, failures, a count.
func (r *Report) Print(w io.Writer) {
	for _, m := range r.Warnings {
		fmt.Fprintln(w, "warn:", m)
	}
	for _, m := range r.Errors {
		fmt.Fprintln(w, "FAIL:", m)
	}
	fmt.Fprintf(w, "%d errors, %d warnings\n", len(r.Errors), len(r.Warnings))
}

const (
	foundHeading = "### Found, not caused by this change"
)

var (
	validModes = []string{"off", "on", "shadow"}
	banned     = []string{"ZeroClaw", "git_forge", "TOOLS.md", "SOP", "GUPPI", "Anek", "Matrix", "broker"}
	// The GitHub role the identity of each stage's persona holds, unless the
	// portfolio gives the stage a role of its own.
	stageGitHubRoles = map[string]string{
		"pm": "github-pm", "research": "github-research", "implement": "github-deliver",
		"review": "github-review", "repro": "github-qa", "qa": "github-qa",
	}
)

// route is one entry of a role's routes, as discobox reads it.
type route struct {
	Hosts   []string  `json:"hosts"`
	Paths   *[]string `json:"paths"`
	Methods []string  `json:"methods"`
	Blocked bool      `json:"blocked"`
	raw     string
}

type roleDoc struct {
	Parameters map[string]any `json:"parameters"`
	Routes     []route        `json:"routes"`
}

func (r *route) paths() []string {
	if r.Paths == nil {
		return nil
	}
	return *r.Paths
}

// methodSet is the route's methods, "*" for any.
func (r *route) methodSet() []string {
	if len(r.Methods) == 0 {
		return []string{"*"}
	}
	m := uniq(r.Methods)
	return m
}

func loadRole(path string) (*roleDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Parameters map[string]any    `json:"parameters"`
		Routes     []json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := &roleDoc{Parameters: doc.Parameters}
	for _, raw := range doc.Routes {
		var r route
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		r.raw = string(raw)
		out.Routes = append(out.Routes, r)
	}
	return out, nil
}

// allows says whether any route that isn't blocked allows method on host for a
// path matching pred. A route without paths allows every path.
func (d *roleDoc) allows(method, host string, pred func(string) bool) bool {
	for _, r := range d.Routes {
		if r.Blocked || !contains(r.Hosts, host) {
			continue
		}
		if len(r.Methods) > 0 && !contains(r.Methods, method) {
			continue
		}
		ps := []string{"/**"}
		if r.Paths != nil {
			ps = *r.Paths
		}
		for _, p := range ps {
			if pred(p) {
				return true
			}
		}
	}
	return false
}

// carvesOutMerge: a blocked route covers a merge path.
func (d *roleDoc) carvesOutMerge() bool {
	for _, r := range d.Routes {
		if !r.Blocked {
			continue
		}
		for _, p := range r.paths() {
			if strings.HasSuffix(p, "/merge") {
				return true
			}
		}
	}
	return false
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func glob(pattern string) []string {
	m, _ := filepath.Glob(pattern)
	sort.Strings(m)
	return m
}

func uniq(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func sameSet(a, b []string) bool {
	a, b = uniq(a), uniq(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func list(s []string) string { return "[" + strings.Join(s, ", ") + "]" }

// firstGroup is the first submatch of re in text, or "" and false.
func firstGroup(re *regexp.Regexp, text string) (string, bool) {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Validate runs every check in the working directory.
func Validate() *Report {
	rep := &Report{}
	roles := map[string]*roleDoc{}
	var roleNames []string
	for _, p := range glob("roles/*.json") {
		name := strings.TrimSuffix(filepath.Base(p), ".json")
		if name == "labels" {
			continue
		}
		d, err := loadRole(p)
		if err != nil {
			rep.errf("%s: invalid JSON: %v", p, err)
			continue
		}
		roles[name] = d
		roleNames = append(roleNames, name)
	}
	hosts := checkForges(rep)
	checkRoles(rep, roles, roleNames, hosts)
	checkPolicies(rep)
	checkConnectors(rep)
	checkLabels(rep)
	checkFound(rep)
	checkProjects(rep)
	skillDirs := checkSkills(rep)
	accounts := checkPersonas(rep, roles, skillDirs)
	checkRoster(rep, accounts)
	checkUsage(rep)
	checkPortfolios(rep, roles, hosts)
	checkCompiledRoles(rep)
	checkAdditions(rep)
	checkLogins(rep)
	return rep
}

// checkLogins warns where the shared persona prose names a login this
// installation's portfolios name: an owner, the operator, the human reviewer, or
// a trusted login. Those belong to the installation, so in an addition
// (local.md, <fragment>.local.md), not in prose every installation shares. A
// person's login matches as a word; an owner (an organization, often a plain word
// such as "lab") only as @owner, `owner` or owner/.
func checkLogins(rep *Report) {
	people, owners := installationLogins()
	if len(people)+len(owners) == 0 {
		return
	}
	var res []*regexp.Regexp
	var names []string
	for _, l := range people {
		res = append(res, regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_-])@?`+regexp.QuoteMeta(l)+`(?:$|[^A-Za-z0-9_-])`))
		names = append(names, l)
	}
	for _, o := range owners {
		q := regexp.QuoteMeta(o)
		res = append(res, regexp.MustCompile("(?i)(?:@"+q+`(?:$|[^A-Za-z0-9_-])|`+"`"+q+"`"+`|(?:^|[^A-Za-z0-9_.-])`+q+`/)`))
		names = append(names, o)
	}
	// personas/*/*.md is every persona's prose and the shared fragments.
	for _, f := range glob("personas/*/*.md") {
		if f == filepath.Join("personas", "_shared", "operator.md") || isAddition(f) {
			continue
		}
		for i, line := range strings.Split(read(f), "\n") {
			for j, re := range res {
				if re.MatchString(line) {
					rep.warnf("%s:%d: names %s, a login of this installation's; put it in local.md or a .local.md", f, i+1, names[j])
				}
			}
		}
	}
}

// installationLogins are the logins the portfolios name, sorted: people (the
// operator when it is a mention, human_reviewer, trusted_code,
// authorize.trusted_authors) and owners that are no person's.
func installationLogins() (people, owners []string) {
	names, err := portfolio.Names(".")
	if err != nil {
		return nil, nil
	}
	var ownerSet []string
	for _, name := range names {
		pf, err := portfolio.Load(".", name)
		if err != nil {
			continue // checkPortfolios reports it
		}
		ownerSet = append(ownerSet, pf.Owner)
		people = append(append(people, pf.Approvers("")...), pf.Operator.Reviewers...)
		raw, err := policy.ReadEffective(".", name)
		if err != nil {
			continue
		}
		var pol struct {
			HumanReviewer string   `yaml:"human_reviewer"`
			TrustedCode   []string `yaml:"trusted_code"`
			Authorize     struct {
				TrustedAuthors []string `yaml:"trusted_authors"`
			} `yaml:"authorize"`
		}
		if yaml.Unmarshal(raw, &pol) != nil {
			continue
		}
		if pol.HumanReviewer != "" {
			people = append(people, pol.HumanReviewer)
		}
		people = append(append(people, pol.TrustedCode...), pol.Authorize.TrustedAuthors...)
	}
	people = uniq(people)
	for _, o := range uniq(ownerSet) {
		if !contains(people, o) {
			owners = append(owners, o)
		}
	}
	return people, owners
}

// isAddition is whether F is a configuration's addition: a persona's local.md or
// local@<role>.md, or a fragment's <fragment>.local.md.
func isAddition(f string) bool {
	b := filepath.Base(f)
	return b == localFile || strings.HasSuffix(b, localSuffix) || (strings.HasPrefix(b, "local"+variantSep) &&
		strings.HasSuffix(b, ".md"))
}

// checkAdditions: an addition adds to a fragment or a variant that exists. One for
// something that doesn't would be compiled into nothing.
func checkAdditions(rep *Report) {
	for _, f := range glob(filepath.Join("personas", "_shared", "*"+localSuffix)) {
		frag := strings.TrimSuffix(filepath.Base(f), localSuffix) + ".md"
		if frag == "user.md" {
			rep.errf("%s: the user fragment is now the operator's: rename it personas/_shared/operator%s", f, localSuffix)
			continue
		}
		if !exists(filepath.Join("personas", "_shared", frag)) {
			rep.warnf("%s: no personas/_shared/%s, so no persona extends it", f, frag)
		}
	}
	for _, f := range glob(filepath.Join("personas", "*", "local"+variantSep+"*.md")) {
		name := filepath.Base(filepath.Dir(f))
		role := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "local"+variantSep), ".md")
		if p, err := parsePersona(".", name); err == nil {
			if _, ok := p.Variants[role]; !ok {
				rep.errf("%s: persona %s has no variant %s to add to", f, name, role)
			}
		}
	}
}

func checkRoles(rep *Report, roles map[string]*roleDoc, names []string, h *forgeHosts) {
	gitHosts, apiHosts, mergeMethod := h.git, h.api, h.mergeMethod
	// No role merges: guppi merges as itself, never through a box.
	for _, role := range names {
		d := roles[role]
		for _, host := range apiHosts {
			merges := d.allows(mergeMethod[host], host, func(p string) bool {
				return strings.HasSuffix(p, "/merge") || strings.HasSuffix(p, "/**")
			})
			if merges && !d.carvesOutMerge() {
				rep.errf("roles/%s: a route could allow a merge on %s and no merge carve-out exists", role, host)
			}
		}
	}

	// Read-only roles: no git push (receive-pack) and no review submission.
	for _, role := range []string{"github-review", "github-qa", "forgejo-review"} {
		d := roles[role]
		if d == nil {
			rep.errf("roles/%s.json missing", role)
			continue
		}
		for _, host := range gitHosts {
			if pushes(d, host) {
				rep.errf("roles/%s: allows git push (receive-pack) on %s", role, host)
			}
		}
		for _, host := range apiHosts {
			if d.allows("POST", host, func(p string) bool { return strings.Contains(p, "/reviews") }) {
				rep.errf("roles/%s: allows submitting a PR review (could approve) on %s", role, host)
			}
		}
	}

	// PM roles: may fetch, never push; no opening PRs.
	for _, role := range []string{"github-pm", "forgejo-pm"} {
		d := roles[role]
		if d == nil {
			continue
		}
		for _, host := range gitHosts {
			if pushes(d, host) {
				rep.errf("roles/%s: PM can git push on %s", role, host)
			}
		}
		for _, host := range apiHosts {
			if d.allows("POST", host, func(p string) bool { return strings.HasSuffix(strings.TrimRight(p, "/"), "/pulls") }) {
				rep.errf("roles/%s: PM can open PRs on %s", role, host)
			}
		}
	}

	// Research (Bill) and replies: one issue wide. Read one issue and comment on
	// it, and nothing else: no code, no git, no GraphQL. With private notes, also
	// comment on the item's notes issue in the inbox, without reading it.
	for _, role := range []string{"github-research", "forgejo-research", "github-reply"} {
		d := roles[role]
		if d == nil {
			rep.errf("roles/%s.json missing", role)
			continue
		}
		var params []string
		for k := range d.Parameters {
			params = append(params, k)
		}
		notes := sameSet(params, []string{"owner", "repo", "issue", "inbox", "notes"})
		if !sameSet(params, []string{"owner", "repo", "issue"}) && !notes {
			rep.errf("roles/%s: must be parameterized by owner, repo and issue (and inbox and notes, for "+
				"private notes)", role)
		}
		for i, r := range d.Routes {
			if r.Blocked {
				continue
			}
			if slices.ContainsFunc(r.Hosts, func(x string) bool { return contains(h.githubGit, x) }) ||
				strings.Contains(r.raw, "graphql") {
				rep.errf("roles/%s: route %d reaches git or GraphQL", role, i)
			}
			methods := r.methodSet()
			for _, p := range r.paths() {
				switch {
				case slices.Equal(methods, []string{"GET"}):
					repoMeta := role == "github-reply" && p == "/repos/${owner}/${repo}"
					if !strings.Contains(p, "/issues/${issue}") && !repoMeta && p != "/api/v1/user" && p != "/api/v1/version" {
						rep.errf("roles/%s: reads %s, outside the one issue", role, p)
					}
				case slices.Equal(methods, []string{"POST"}) && strings.HasSuffix(p, "/issues/${issue}/comments"):
				case notes && slices.Equal(methods, []string{"POST"}) && p == notesCommentsPath:
				default:
					rep.errf("roles/%s: route %d allows %s on %s", role, i, list(methods), p)
				}
			}
		}
	}
}

// pushes is whether role D could allow a git push on HOST: a POST to a
// receive-pack path, or to every path under one.
func pushes(d *roleDoc, host string) bool {
	return d.allows("POST", host, func(p string) bool {
		return strings.HasSuffix(p, "/**") || strings.Contains(p, "receive-pack")
	})
}

// notesCommentsPath is where a box comments on its item's private notes.
const notesCommentsPath = "/repos/${owner}/${inbox}/issues/${notes}/comments"

// allSuffix: every path ends with one of the suffixes.
func allSuffix(paths []string, suffixes ...string) bool {
	for _, p := range paths {
		ok := false
		for _, s := range suffixes {
			if strings.HasSuffix(p, s) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// checkPolicies checks every portfolio's effective policy, as parsed. What a base
// file may set is portfolio.Load's to check.
func checkPolicies(rep *Report) {
	names, err := portfolio.Names(".")
	if err != nil {
		rep.errf("%s: %v", portfolio.Dir, err)
	}
	for _, name := range names {
		path := filepath.Join(portfolio.Dir, name+".yaml") + " policy"
		eff, err := policy.ReadEffective(".", name)
		if err != nil {
			rep.errf("%v", err)
			continue
		}
		if pf, err := portfolio.Load(".", name); err == nil {
			if _, err := loadPolicy(name, pf.Owner); err != nil {
				rep.errf("%v", err)
			}
		}
		var keys map[string]any
		var pol struct {
			Mode  any `yaml:"mode"`
			Merge struct {
				Enabled *bool `yaml:"enabled"`
			} `yaml:"merge"`
			PublicReplies struct {
				Enabled *bool `yaml:"enabled"`
			} `yaml:"public_replies"`
			Authorize struct {
				Classes []string `yaml:"classes"`
			} `yaml:"authorize"`
			TrustedCode []string          `yaml:"trusted_code"`
			Community   *policy.Community `yaml:"community"`
		}
		if err := yaml.Unmarshal(eff, &keys); err != nil {
			rep.errf("%s: %v", path, err)
			continue
		}
		if err := yaml.Unmarshal(eff, &pol); err != nil {
			rep.errf("%s: %v", path, err)
			continue
		}
		if m, ok := pol.Mode.(string); !ok || !contains(validModes, m) {
			rep.errf("%s: mode must be one of %s", path, list(validModes))
		}
		switch {
		case pol.Merge.Enabled == nil:
			rep.errf("%s: needs merge.enabled", path)
		case isPrivate(name) && *pol.Merge.Enabled:
			rep.errf("%s: nothing in the private portfolio is auto-merged", path)
		}
		for _, c := range []string{"class/security", "class/compliance", "class/feature", "class/question"} {
			if contains(pol.Authorize.Classes, c) {
				rep.errf("%s: %s can never be authorized by policy", path, c)
			}
		}
		switch {
		case pol.PublicReplies.Enabled == nil:
			rep.errf("%s: needs public_replies.enabled", path)
		case isPrivate(name) && *pol.PublicReplies.Enabled:
			rep.errf("%s: the private portfolio's issues are private; no automated replies", path)
		}
		if len(pol.TrustedCode) == 0 {
			rep.errf("%s: needs trusted_code, a non-empty list of logins", path)
		}
		if _, _, err := pol.Community.Resolve(); err != nil {
			rep.errf("%s: %v", path, err)
		}
		for _, key := range []string{"max_in_flight", "protected_paths", "send_backs", "digest"} {
			if _, ok := keys[key]; !ok {
				rep.errf("%s: needs %s", path, key)
			}
		}
	}
}

// checkConnectors: every box runs without the launcher's claude.ai connectors.
func checkConnectors(rep *Report) {
	for _, ls := range glob("dist/*/launch.sh") {
		if !strings.Contains(read(ls), "args+=(-e ENABLE_CLAUDEAI_MCP_SERVERS=false)") {
			rep.errf("%s: must pass -e ENABLE_CLAUDEAI_MCP_SERVERS=false (connectors reach outside every route)", ls)
		}
	}
}

var (
	reDocLabel = regexp.MustCompile("`((?:status|class|needs|auto|review)/[a-z-]+)`")
)

// checkLabels: roles/labels.json is the vocabulary, each label's description says
// what it means (GitHub takes under 100 characters), and every label the pipeline
// names is in it.
func checkLabels(rep *Report) {
	var labels []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(read("roles/labels.json")), &labels); err != nil {
		rep.errf("roles/labels.json: %v", err)
		return
	}
	names := map[string]bool{}
	for _, l := range labels {
		if names[l.Name] {
			rep.errf("roles/labels.json: %s is listed twice", l.Name)
		}
		names[l.Name] = true
		if l.Description == "" || len(l.Description) >= 100 {
			rep.errf("roles/labels.json: %s needs a description under 100 characters", l.Name)
		}
	}
	for _, n := range uniq(submatches(reDocLabel, read("personas/_shared/pipeline.md"))) {
		if !names[n] {
			rep.errf("personas/_shared/pipeline.md: %s is not in roles/labels.json", n)
		}
	}
}

func submatches(re *regexp.Regexp, text string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// checkFound: Khan files found bugs by parsing one exact heading; every producer
// must use it.
func checkFound(rep *Report) {
	for _, f := range []string{
		"personas/_shared/pipeline.md", "personas/_shared/found-bugs.md", "skills/deliver-issue/SKILL.md",
		"skills/review-pr/SKILL.md", "skills/verify-pr/SKILL.md",
		"skills/reproduce-issue/SKILL.md", "skills/authorize-issue/SKILL.md",
	} {
		if !exists(f) {
			continue
		}
		text := read(f)
		if !strings.Contains(text, foundHeading) && !strings.Contains(text, `"Found, not caused by this change"`) {
			rep.errf("%s: must name the found-bugs section exactly (%q)", f, foundHeading)
		}
	}
}

// checkProjects checks the roles the compile generates for every project.
func checkProjects(rep *Report) {
	pfs, order, err := portfolios()
	if err != nil {
		return // checkPortfolios reports it
	}
	projects, err := allProjects(pfs, order)
	if err != nil {
		rep.errf("%v", err)
		return
	}
	pnames := make([]string, 0, len(projects))
	for n := range projects {
		pnames = append(pnames, n)
	}
	sort.Strings(pnames)
	for _, pname := range pnames {
		pr := projects[pname]
		owner, host, maxWrite, repos := pr.Owner, pr.Host, pr.MaxWrite, pr.repoNames()
		rdir := "roles/projects/" + pname
		files := glob(rdir + "/*.json")
		if len(files) == 0 {
			rep.errf("%s: no generated roles; run guppi personas compile", rdir)
			continue
		}
		var prefixes []string
		for _, r := range repos {
			prefixes = append(prefixes, "/api/v1/repos/"+owner+"/"+r)
		}
		for _, r := range repos {
			prefixes = append(prefixes, "/"+owner+"/"+r)
		}
		for _, f := range files {
			d, err := loadRole(f)
			if err != nil {
				rep.errf("%s: invalid JSON: %v", f, err)
				continue
			}
			base := strings.TrimSuffix(filepath.Base(f), ".json")
			kind, rest, _ := strings.Cut(base, ".")
			var write []string
			if rest != "" {
				write = strings.Split(rest, "+")
			}
			if (kind != "deliver" && kind != "review") || (kind == "deliver") != (len(write) > 0) {
				rep.errf("%s: unexpected generated role name", f)
				continue
			}
			for _, w := range write {
				if !contains(repos, w) {
					rep.errf("%s: names repos outside project %s", f, pname)
					break
				}
			}
			if len(uniq(write)) > maxWrite {
				rep.errf("%s: pushes to %d repos, max_write is %d", f, len(uniq(write)), maxWrite)
			}
			for i, r := range d.Routes {
				if !slices.Equal(r.Hosts, []string{host}) {
					rep.errf("%s: route %d reaches hosts %s, project host is %s", f, i, list(r.Hosts), host)
				}
				if r.Blocked {
					continue
				}
				for _, p := range r.paths() {
					hit := false
					for _, pre := range prefixes {
						if p == pre || strings.HasPrefix(p, pre+"/") || strings.HasPrefix(p, pre+".git/") {
							hit = true
						}
					}
					if p != "/api/v1/user" && p != "/api/v1/version" && !hit {
						rep.errf("%s: path %s is outside project %s", f, p, pname)
					}
					if strings.Contains(p, "receive-pack") || contains(r.Methods, "PATCH") || strings.HasSuffix(p, "/pulls") {
						parts := strings.Split(p, "/")
						idx := 2
						if strings.HasPrefix(p, "/api/") {
							idx = 5
						}
						repo := ""
						if idx < len(parts) {
							repo = strings.TrimSuffix(parts[idx], ".git")
						}
						if !contains(write, repo) {
							rep.errf("%s: %s writes to %s, which the role name doesn't grant", f, p, repo)
						}
					}
					if strings.Contains(p, "/merge") || strings.Contains(p, "/reviews") {
						rep.errf("%s: route %d reaches %s", f, i, p)
					}
				}
			}
			if !d.carvesOutMerge() {
				rep.errf("%s: no merge carve-out", f)
			}
		}
	}
}

var (
	reFrontmatter = regexp.MustCompile(`\A---\n((?s:.*?))\n---\n`)
	reDescription = regexp.MustCompile(`(?m)^description:`)
	reProhibited  = regexp.MustCompile(`(?m)^## Prohibited`)
	reGhWrite     = regexp.MustCompile(`\bgh (pr|issue) (create|comment|edit|review|merge|close)\b`)
)

// personaNames is every persona's directory name: personas/* but _shared and the
// like.
func personaNames() []string {
	var out []string
	for _, pdir := range glob("personas/*") {
		if info, err := os.Stat(pdir); err == nil && info.IsDir() && !strings.HasPrefix(filepath.Base(pdir), "_") {
			out = append(out, filepath.Base(pdir))
		}
	}
	return out
}

// usedSkills is every skill a persona names.
func usedSkills() map[string]bool {
	used := map[string]bool{}
	for _, name := range personaNames() {
		p, err := parsePersona(".", name)
		if err != nil {
			continue // checkPersonas reports it
		}
		for _, s := range p.Skills {
			used[s] = true
		}
		for _, v := range p.Variants {
			for _, s := range v.Skills {
				used[s] = true
			}
		}
	}
	return used
}

// checkSkills checks this repository's own skills and returns them by name. The
// house sections are required of a skill a persona uses; a skill no persona uses
// (one copied in from elsewhere) only warns, until one adopts it.
func checkSkills(rep *Report) map[string]string {
	out := map[string]string{}
	used := usedSkills()
	for _, p := range glob("skills/*/SKILL.md") {
		name := filepath.Base(filepath.Dir(p))
		out[name] = p
		text := read(p)
		fm, ok := firstGroup(reFrontmatter, text)
		if !ok {
			rep.errf("%s: no frontmatter", p)
			continue
		}
		if !regexp.MustCompile(`(?m)^name:\s*` + regexp.QuoteMeta(name) + `\s*$`).MatchString(fm) {
			rep.errf("%s: frontmatter name must be %s", p, name)
		}
		if !reDescription.MatchString(fm) {
			rep.errf("%s: frontmatter needs a description", p)
		}
		// guppi's house rules hold a skill it ships, as shipped, to errors. A
		// skill of the configuration's own (new, replaced, or added to) is the
		// operator's: they only warn.
		house := rep.errf
		switch {
		case !used[name]:
			house = func(format string, a ...any) { rep.warnf(format+" (before a persona uses it)", a...) }
		case !shippedAsIs(p):
			house = func(format string, a ...any) { rep.warnf(format+" (guppi's house rule, for its own skills)", a...) }
		}
		if !strings.Contains(text, "## Not this skill") {
			house("%s: needs a '## Not this skill' section", p)
		}
		if !reProhibited.MatchString(text) {
			house("%s: needs a '## Prohibited' section at the end", p)
		}
		if reGhWrite.MatchString(text) && !strings.Contains(text, "Don't use") &&
			!strings.Contains(text, "not `gh") && !strings.Contains(text, "GraphQL") {
			rep.warnf("%s: mentions a gh write subcommand; writes must be REST (gh api)", p)
		}
	}
	return out
}

// shippedAsIs says whether the file at P, relative to the working directory, is
// the one guppi ships at that path, unchanged.
func shippedAsIs(p string) bool {
	b, err := os.ReadFile(p)
	return err == nil && defaults.FileHash(filepath.ToSlash(p)) == contentKey(b, true)
}

var (
	reDoesNot = regexp.MustCompile(`(?i)not your scope|does not do|you do not`)
)

// checkPersonas checks every persona and returns each one's forge accounts.
func checkPersonas(rep *Report, roles map[string]*roleDoc, skillDirs map[string]string) map[string][]string {
	accounts := map[string][]string{}
	for _, name := range personaNames() {
		pdir := filepath.Join("personas", name)
		man := filepath.Join(pdir, "persona.yaml")
		if !exists(man) {
			rep.errf("%s: no persona.yaml", pdir)
			continue
		}
		p, err := parsePersona(".", name)
		if err != nil {
			rep.errf("%v", err)
			continue
		}
		checkProse(rep, pdir)
		for _, f := range p.Instructions {
			if !slices.Contains(defaultInstructions, f) && !exists(filepath.Join(pdir, f)) {
				rep.errf("%s: instructions file %s not found", man, f)
			}
		}
		checkPersonaRefs(rep, man, pdir, "", p.Extends, nil, p.Skills, skillDirs)
		p.dropForeignVariants()
		for _, pr := range p.checkVariants() {
			rep.errf("%s: %s", man, pr)
		}
		for _, role := range sortedVariants(p.Variants) {
			v := p.Variants[role]
			checkPersonaRefs(rep, man, pdir, "variants."+role+": ", v.Extends, v.Instructions, v.Skills, skillDirs)
		}
		for _, kind := range sortedIdentityKinds(p) {
			id := p.Identity[kind]
			if id.Account != "" {
				accounts[name] = append(accounts[name], id.Account)
			}
			for _, r := range uniq(id.AltRoles) {
				if roles[r] == nil {
					rep.errf("%s: alt role %s has no roles/%s.json", man, r, r)
				}
			}
			if id.Role != "" && roles[id.Role] == nil {
				rep.errf("%s: role %s has no roles/%s.json", man, id.Role, id.Role)
			}
		}
	}
	return accounts
}

// checkPersonaRefs: the fragments, instruction files (in the persona's directory
// PDIR) and skills a persona or one of its variants (WHAT) names exist.
func checkPersonaRefs(rep *Report, man, pdir, what string, extends, instructions, skills []string,
	skillDirs map[string]string) {
	for _, s := range skills {
		if skillDirs[s] == "" {
			rep.errf("%s: %sskill %s not found", man, what, s)
		}
	}
	for _, frag := range extends {
		if !exists(filepath.Join("personas", "_shared", frag+".md")) {
			rep.errf("%s: %sshared fragment %s not found", man, what, frag)
		}
	}
	for _, f := range instructions {
		if !exists(filepath.Join(pdir, f)) {
			rep.errf("%s: %sinstructions file %s not found", man, what, f)
		}
	}
}

// sortedIdentityKinds is the forge kinds P has an identity on, sorted.
func sortedIdentityKinds(p *persona) []string {
	kinds := make([]string, 0, len(p.Identity))
	for k := range p.Identity {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	return kinds
}

// checkProse checks a persona's identity, role, soul and rules.
func checkProse(rep *Report, pdir string) {
	for _, f := range []string{"identity.md", "role.md", "soul.md", "rules.md"} {
		fp := filepath.Join(pdir, f)
		if contains(optionalInstructions, f) && !exists(fp) {
			continue
		}
		if !exists(fp) {
			rep.errf("%s: missing", fp)
			continue
		}
		text := read(fp)
		for _, word := range banned {
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`).MatchString(text) {
				rep.warnf("%s: mentions %s (zeroclaw-era)", fp, word)
			}
		}
		var long []int
		for i, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			l := strings.TrimLeft(line, " \t")
			// A placeholder counts as its key: it renders as a name about that long.
			if utf8.RuneCountInString(placeholderRe.ReplaceAllString(line, "$1")) > 90 && !strings.HasPrefix(l, "|") &&
				!strings.HasPrefix(l, "```") && !strings.HasPrefix(l, "http") {
				long = append(long, i+1)
			}
		}
		if len(long) > 0 {
			rep.warnf("%s: %d lines over 90 chars (first at %d)", fp, len(long), long[0])
		}
	}
	if soul := filepath.Join(pdir, "soul.md"); exists(soul) && !strings.Contains(strings.ToLower(read(soul)), "failure mode") {
		rep.errf("%s: needs a 'Failure mode to watch' section", soul)
	}
	// What the agent does not do: in its identity, or its job (role.md).
	if ident := filepath.Join(pdir, "identity.md"); exists(ident) &&
		!reDoesNot.MatchString(read(ident)+read(filepath.Join(pdir, "role.md"))) {
		rep.errf("%s: must state what the agent does not do (here or in role.md)", ident)
	}
	if rules := filepath.Join(pdir, "rules.md"); exists(rules) && !reProhibited.MatchString(read(rules)) {
		rep.errf("%s: prohibitions go last under '## Prohibited'", rules)
	}
}

var (
	reEnvLine     = regexp.MustCompile(`(?m)^([A-Z_]+)='([^']*)'`)
	reMention     = regexp.MustCompile("(^|[^A-Za-z0-9_`/.-])@[A-Za-z0-9-]")
	reLink        = regexp.MustCompile(`https?://`)
	rePlaceholder = regexp.MustCompile(`\{\{([A-Z]+)\}\}`)
)

// checkRoster: the reply script trusts logins from roster.env; they must be the
// roster's own, and its templates carry no mentions, links or stray placeholders.
func checkRoster(rep *Report, accounts map[string][]string) {
	renv := "skills/reply-issue/roster.env"
	if !exists(renv) {
		return
	}
	env := map[string]string{}
	for _, m := range reEnvLine.FindAllStringSubmatch(read(renv), -1) {
		env[m[1]] = m[2]
	}
	holders := stageAccounts(accounts)
	for _, kv := range [][2]string{{"SELF_LOGIN", "pm"}, {"QA_LOGIN", "repro"}} {
		if v, ok := env[kv[0]]; !ok || !contains(holders[kv[1]], v) {
			rep.errf("%s: %s=%q is not the account of a persona holding the %s stage", renv, kv[0], v, kv[1])
		}
	}
	for _, login := range strings.Fields(env["DEV_LOGINS"]) {
		if !contains(holders["implement"], login) {
			rep.errf("%s: DEV_LOGINS has %s, not the account of a persona holding the implement stage", renv, login)
		}
	}
	for _, t := range glob("skills/reply-issue/templates/*.md") {
		body := read(t)
		if reMention.MatchString(body) || reLink.MatchString(body) {
			rep.errf("%s: templates carry no mentions and no links", t)
		}
		for _, ph := range submatches(rePlaceholder, body) {
			if !contains([]string{"OWNER", "REPO", "SHA", "PR", "NEEDED"}, ph) {
				rep.errf("%s: unknown placeholder {{%s}}", t, ph)
			}
		}
	}
}

// stageAccounts is, by stage, the accounts (ACCOUNTS, by persona) of every persona
// that holds it in some portfolio.
func stageAccounts(accounts map[string][]string) map[string][]string {
	out := map[string][]string{}
	pfs, order, err := portfolios()
	if err != nil {
		return out
	}
	for _, n := range order {
		for _, st := range portfolio.StageNames {
			if who := pfs[n].Who(st); who != "" {
				out[st] = append(out[st], accounts[who]...)
			}
		}
	}
	return out
}

// checkUsage checks the Claude usage budget, policy/usage.json.
func checkUsage(rep *Report) {
	const path = "usage.json"
	data, err := os.ReadFile(path)
	if err != nil {
		rep.errf("%s: %v", path, err)
		return
	}
	// What the file leaves out is guppi's default (policy.LoadUsageFrom): the checks
	// are of the values guppi runs with.
	u, err := policy.LoadUsageFrom(data)
	if err != nil {
		rep.errf("%s: %v", path, err)
		return
	}
	for _, f := range []struct {
		key string
		v   float64
	}{
		{"launch.max_5h", u.Launch.Max5h},
		{"launch.weekly_share", u.Launch.WeeklyShare},
		{"pause.max_5h", u.Pause.Max5h},
		{"pause.max_7d", u.Pause.Max7d},
	} {
		if f.v <= 0 || f.v > 1 {
			rep.errf("%s: %s must be a fraction in (0, 1]", path, f.key)
		}
	}
	// Pausing below the launch limit would stop boxes the gate just let start.
	if u.Pause.Max5h <= u.Launch.Max5h {
		rep.errf("%s: pause.max_5h must be above launch.max_5h", path)
	}
	if u.Pause.Max7d <= u.Launch.WeeklyShare {
		rep.errf("%s: pause.max_7d must be above launch.weekly_share", path)
	}
	if u.Launch.MaxRunning < 1 {
		rep.errf("%s: launch.max_running must be a positive integer", path)
	}
	if m := u.Pause.Method; m != "" && m != "interrupt" && m != "stop" {
		rep.errf("%s: pause.method must be interrupt or stop", path)
	}
	personas := map[string]bool{}
	for _, p := range glob("personas/*/persona.yaml") {
		personas[filepath.Base(filepath.Dir(p))] = true
	}
	var keys []string
	for k := range u.Priority {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k != "default" && !personas[k] {
			rep.errf("%s: priority names unknown persona %s", path, k)
		}
	}
	// Capacity: accounts, windows, curves.
	for _, e := range u.CheckCapacity() {
		rep.errf("%s: %s", path, e)
	}
	for _, n := range sortedKeys(u.PersonaAccounts) {
		if !personas[n] {
			rep.errf("%s: persona_accounts names unknown persona %s", path, n)
		}
	}
}
