package persona

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// checkPortfolios checks portfolios/*.yaml (portfolio.Problems: names, stages,
// personas, accounts, roles) and what each stage's role may do: every route it
// allows stays on the portfolio's forge (its web and API hosts, and on GitHub its
// MCP server) and inside its owner (literally, or as ${owner}, which guppi fills
// with the portfolio's; on GitHub a wildcard owner too, since there the App's
// installation is what decides which owners a token reaches); the stages that judge or
// answer (review, qa, repro, research) get a role that can't push or submit a
// review; and only the merge stage gets a merge role. A role that already failed
// its own checks is reported once, as the role, not again for each stage.
func checkPortfolios(rep *Report, roles map[string]*roleDoc, h *forgeHosts) {
	broken := map[string]bool{}
	for _, e := range rep.Errors {
		if r, ok := strings.CutPrefix(e, "roles/"); ok {
			broken[strings.TrimSuffix(strings.SplitN(r, ":", 2)[0], ".json")] = true
		}
	}
	for _, pr := range portfolio.Problems(".") {
		rep.errf("%s", pr)
	}
	for _, path := range glob("portfolios/*.yaml") {
		name := strings.TrimSuffix(path[len("portfolios/"):], ".yaml")
		p, err := portfolio.Load(".", name)
		if err != nil {
			continue // reported above
		}
		for _, bad := range p.Notify.Check(func(key string) bool {
			_, err := os.Stat(config.KeyPath(key)) // the real root's: the check runs in a copy
			return err == nil
		}) {
			rep.errf("%s: %s", path, bad)
		}
		for _, st := range portfolio.StageNames {
			if st == portfolio.MergeStage {
				continue // guppi's own: no box, no role
			}
			role := p.StageRole(st)
			d := roles[role]
			if d == nil {
				rep.errf("%s: stage %s's role %s has no roles/%s.json", path, st, role, role)
				continue
			}
			if want := stageGitHubRoles[st]; p.Kind == forgeOrder[0] && p.Stages[st].Role == "" && role != want {
				rep.errf("%s: stage %s is %s's, whose GitHub role is %s; the stage needs %s", path, st, p.Who(st), role, want)
			}
			if broken[role] {
				continue
			}
			for _, bad := range outsideOwner(d, p) {
				rep.errf("%s: stage %s's role %s %s", path, st, role, bad)
			}
			switch st {
			case "review", "qa", "repro", "research":
				for _, host := range h.git {
					if d.allows("POST", host, func(p string) bool {
						return strings.HasSuffix(p, "/**") || strings.Contains(p, "receive-pack")
					}) {
						rep.errf("%s: stage %s's role %s allows git push on %s", path, st, role, host)
					}
				}
				for _, host := range h.api {
					if d.allows("POST", host, func(p string) bool { return strings.Contains(p, "/reviews") }) {
						rep.errf("%s: stage %s's role %s allows submitting a PR review on %s", path, st, role, host)
					}
				}
			}
		}
	}
}

// checkCompiledRoles checks the roles the compile rendered for each portfolio
// (dist/<persona>/roles/<portfolio>/*.json): each is for a portfolio the persona
// holds a stage in, names no ${owner} left unfilled, and stays on that
// portfolio's forge and inside its owner. This is the isolation between
// portfolios that share a forge: a persona with no stage in one has no role that
// reaches its owner.
func checkCompiledRoles(rep *Report) {
	pfs, order, err := portfolios()
	if err != nil {
		return // checkPortfolios reports it
	}
	for _, f := range glob(filepath.Join("dist", "*", "roles", "*", "*.json")) {
		parts := strings.Split(filepath.ToSlash(f), "/")
		unit, pf := parts[1], parts[3]
		if pf == "projects" {
			continue // checkProjects'
		}
		who, _, _ := strings.Cut(unit, variantSep)
		p := pfs[pf]
		if p == nil {
			rep.errf("%s: no portfolio %s", f, pf)
			continue
		}
		if member, _ := memberships(pfs, order, who); !contains(member, pf) {
			rep.errf("%s: %s holds no stage in portfolio %s, so has no role there", f, who, pf)
		}
		if strings.Contains(read(f), "${"+ownerParam+"}") {
			rep.errf("%s: ${%s} is left unfilled", f, ownerParam)
		}
		d, err := loadRole(f)
		if err != nil {
			rep.errf("%s: invalid JSON: %v", f, err)
			continue
		}
		if _, ok := d.Parameters[ownerParam]; ok {
			rep.errf("%s: still takes an %s parameter; the portfolio's owner is filled in", f, ownerParam)
		}
		for _, bad := range outsideOwner(d, p) {
			rep.errf("%s: %s", f, bad)
		}
	}
}

// githubMCP is GitHub's hosted MCP server: a GitHub forge's too.
const githubMCP = "api.githubcopilot.com"

// outsideOwner is what role D allows beyond portfolio P's forge and owner: an
// allowed route on another host, or a path into another owner's repositories or
// organization.
func outsideOwner(d *roleDoc, p *portfolio.Portfolio) []string {
	api := p.Host
	if u, err := url.Parse(p.API()); err == nil && u.Host != "" {
		api = u.Host
	}
	hosts := map[string]bool{p.Host: true, api: true}
	github := p.Kind == "github"
	if github {
		hosts[githubMCP] = true
	}
	var out, others []string
	for i, r := range d.Routes {
		if r.Blocked {
			continue
		}
		for _, h := range r.Hosts {
			if !hosts[h] {
				out = append(out, fmt.Sprintf("route %d reaches %s, not %s", i, h, strings.Join(hostList(hosts), " or ")))
			}
		}
		for _, h := range r.Hosts {
			if h == githubMCP || !hosts[h] {
				continue // MCP paths name no owner; another host is reported above
			}
			for _, path := range r.paths() {
				o, ok := pathOwner(path, h == api && api != p.Host)
				if !ok || o == p.Owner || o == "${owner}" || (github && strings.Trim(o, "*") == "") {
					continue
				}
				others = append(others, path)
			}
			break // the paths are the same on each of the route's hosts
		}
	}
	if len(others) > 0 {
		out = append(out, fmt.Sprintf("allows %d paths outside owner %s, such as %s", len(others), p.Owner, others[0]))
	}
	return out
}

// pathOwner is the owner a forge path names: on an API host of its own (GitHub's
// api.github.com), /repos/OWNER/…, /orgs/OWNER/… or /users/OWNER/…; on a web
// host, an API path under /api/vN/ (Forgejo's /api/v1, GitHub Enterprise's
// /api/v3) the same way, or a git path /OWNER/REPO.git/…. Other API paths name
// none.
func pathOwner(p string, apiHost bool) (string, bool) {
	seg := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if !apiHost {
		if len(seg) >= 2 && seg[0] == "api" {
			seg = seg[2:]
			apiHost = true
		} else if len(seg) >= 2 {
			return seg[0], true
		}
	}
	if apiHost && len(seg) >= 2 && (seg[0] == "repos" || seg[0] == "orgs" || seg[0] == "users") {
		return seg[1], true
	}
	return "", false
}

func hostList(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
