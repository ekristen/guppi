package persona

// Projects: several repositories worked as one, under a portfolio's projects:
// key. Discobox role parameters are single path segments and a box holds one
// standing binding per variable, so a role covering several repositories has to
// name them literally. The compile therefore generates the project roles:
//
//	roles/projects/<project>/review.json             read all, comment all
//	roles/projects/<project>/deliver.<a>[+<b>].json  ...and push/PR to a, b
//
// one deliver role for every write set up to max_write repositories, so every
// role a box can get is a file config check checks.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ekristen/guppi/pkg/portfolio"
)

type projectRepo struct {
	Name  string
	About string
}

// project is a portfolio's project, with the portfolio's forge kind, host and
// owner.
type project struct {
	Name      string
	Portfolio string
	Forge     string
	Host      string
	Owner     string
	Tracking  string
	MaxWrite  int
	Repos     []projectRepo
}

func (pr *project) repoNames() []string {
	out := make([]string, len(pr.Repos))
	for i, r := range pr.Repos {
		out[i] = r.Name
	}
	return out
}

// projectKind maps a persona's single-repo role to its project counterpart.
var projectKind = map[string]string{
	"forgejo-deliver": "deliver",
	"forgejo-review":  "review",
}

// allProjects is every portfolio's projects, by name, checked.
func allProjects(pfs map[string]*portfolio.Portfolio, order []string) (map[string]*project, error) {
	out := map[string]*project{}
	for _, pn := range order {
		pf := pfs[pn]
		names := make([]string, 0, len(pf.Projects))
		for n := range pf.Projects {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, name := range names {
			src := pf.Projects[name]
			where := fmt.Sprintf("portfolios/%s.yaml: project %s", pn, name)
			if other, ok := out[name]; ok {
				return nil, fmt.Errorf("%s: portfolio %s has a project %s too", where, other.Portfolio, name)
			}
			if literal(name) != nil {
				return nil, fmt.Errorf("%s: a project name is one path segment", where)
			}
			if pf.Kind != "forgejo" {
				return nil, fmt.Errorf("%s: projects are on Forgejo only, not %s", where, pf.Kind)
			}
			pr := &project{Name: name, Portfolio: pn, Forge: pf.Kind, Host: pf.Host, Owner: pf.Owner,
				Tracking: src.Tracking, MaxWrite: src.MaxWrite}
			if pr.MaxWrite <= 0 {
				pr.MaxWrite = 1
			}
			seen := map[string]bool{}
			for _, r := range src.Repos {
				if literal(r.Name) != nil || seen[r.Name] {
					return nil, fmt.Errorf("%s: bad or duplicate repo %q", where, r.Name)
				}
				seen[r.Name] = true
				pr.Repos = append(pr.Repos, projectRepo{Name: r.Name, About: r.About})
			}
			if len(pr.Repos) == 0 {
				return nil, fmt.Errorf("%s: needs repos", where)
			}
			if pr.Tracking != "" && !seen[pr.Tracking] {
				return nil, fmt.Errorf("%s: tracking repo %q is not in repos", where, pr.Tracking)
			}
			out[name] = pr
		}
	}
	return out, nil
}

// literal accepts what discobox accepts as a path segment.
func literal(s string) error {
	if s == "" || s == "." || s == ".." {
		return fmt.Errorf("empty or dot segment")
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._~-", c)) {
			return fmt.Errorf("segment %q has %q", s, c)
		}
	}
	return nil
}

// writeSets is every non-empty subset of repos up to max, each sorted.
func writeSets(repos []string, max int) [][]string {
	sorted := append([]string(nil), repos...)
	sort.Strings(sorted)
	var out [][]string
	var rec func(start int, cur []string)
	rec = func(start int, cur []string) {
		if len(cur) > 0 {
			out = append(out, append([]string(nil), cur...))
		}
		if len(cur) == max {
			return
		}
		for i := start; i < len(sorted); i++ {
			rec(i+1, append(cur, sorted[i]))
		}
	}
	rec(0, nil)
	return out
}

func roleFile(kind string, write []string) string {
	if kind == "review" {
		return "review.json"
	}
	return "deliver." + strings.Join(write, "+") + ".json"
}

// projectRole builds a Forgejo role for a project. Every repository is
// readable (API and git fetch, with or without the .git suffix) and takes
// issue/PR conversation comments; repositories in write also take a push and
// a PR. Merge and review submission are blocked everywhere.
func projectRole(pr *project, kind string, write []string) map[string]any {
	h := []string{pr.Host}
	var read, fetchInfo, fetchPack, comment []string
	for _, r := range pr.repoNames() {
		base := "/api/v1/repos/" + pr.Owner + "/" + r
		read = append(read, base, base+"/**")
		comment = append(comment, base+"/issues/*/comments")
		for _, g := range []string{"/" + pr.Owner + "/" + r + ".git", "/" + pr.Owner + "/" + r} {
			fetchInfo = append(fetchInfo, g+"/info/refs")
			fetchPack = append(fetchPack, g+"/git-upload-pack")
		}
	}
	read = append(read, "/api/v1/user", "/api/v1/version")
	routes := []any{
		map[string]any{"hosts": h, "paths": read, "methods": []string{"GET"}},
		map[string]any{"hosts": h, "paths": fetchInfo, "methods": []string{"GET"}},
		map[string]any{"hosts": h, "paths": fetchPack, "methods": []string{"POST"}},
		map[string]any{"hosts": h, "paths": comment, "methods": []string{"POST"}},
	}
	desc := fmt.Sprintf("Generated by guppi from portfolios/%s.yaml. Reviewer or verifier on project %s: "+
		"read and fetch every project repository, comment on issues and PRs. No push, no review submission, no merge, no labels.",
		pr.Portfolio, pr.Name)
	if kind == "deliver" {
		var push, pulls, pullEdit []string
		for _, w := range write {
			for _, g := range []string{"/" + pr.Owner + "/" + w + ".git", "/" + pr.Owner + "/" + w} {
				push = append(push, g+"/git-receive-pack")
			}
			base := "/api/v1/repos/" + pr.Owner + "/" + w
			pulls = append(pulls, base+"/pulls")
			pullEdit = append(pullEdit, base+"/pulls/*")
		}
		routes = append(routes,
			map[string]any{"hosts": h, "paths": push, "methods": []string{"POST"}},
			map[string]any{"hosts": h, "paths": pulls, "methods": []string{"POST"}},
			map[string]any{"hosts": h, "paths": pullEdit, "methods": []string{"PATCH"}},
		)
		desc = fmt.Sprintf("Generated by guppi from portfolios/%s.yaml. Developer on project %s: "+
			"read and fetch every project repository, comment on issues and PRs, push and open or edit PRs only in %s. "+
			"No merge, no review submission, no labels.", pr.Portfolio, pr.Name, strings.Join(write, ", "))
	}
	routes = append(routes, map[string]any{
		"hosts":   h,
		"paths":   []string{"/api/v1/repos/*/*/pulls/*/merge", "/api/v1/repos/*/*/pulls/*/reviews/**"},
		"blocked": true,
		"methods": []string{"POST", "PUT", "PATCH", "DELETE"},
	})
	return map[string]any{"version": 1, "description": desc, "routes": routes}
}

// generateProjectRoles writes roles/projects/<name>/ for every project,
// replacing what was there.
func generateProjectRoles(rolesDir string, projects map[string]*project) error {
	names := make([]string, 0, len(projects))
	for n := range projects {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		pr := projects[name]
		dir := filepath.Join(rolesDir, "projects", name)
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		write := func(kind string, set []string) error {
			return os.WriteFile(filepath.Join(dir, roleFile(kind, set)), mustJSON(projectRole(pr, kind, set)), 0o644)
		}
		if err := write("review", nil); err != nil {
			return err
		}
		for _, set := range writeSets(pr.repoNames(), pr.MaxWrite) {
			if err := write("deliver", set); err != nil {
				return err
			}
		}
	}
	return nil
}

// projectContext is the persona's standing knowledge of its projects.
func projectContext(projects []*project, kinds map[string]string) string {
	if len(projects) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Projects\n\n")
	b.WriteString("Some work spans several repositories. A box launched for a project can read and fetch\n")
	b.WriteString("all of its repositories and comment on their issues and PRs. ")
	if kinds["deliver"] != "" {
		b.WriteString("It can push and open PRs only\nin the repositories your launch prompt names; anything else is refused.\n")
	} else {
		b.WriteString("It can't push anywhere.\n")
	}
	b.WriteString("The box's source repository is your working directory; clone any other one you need\ninto `$HOME/src/<repo>`.\n\n")
	for _, pr := range projects {
		fmt.Fprintf(&b, "### %s (%s, `%s`)\n\n", pr.Name, forgeTitle(pr.Forge), pr.Host)
		for _, r := range pr.Repos {
			fmt.Fprintf(&b, "- `%s/%s`: %s\n", pr.Owner, r.Name, r.About)
		}
		fmt.Fprintf(&b, "\nClone: `git clone https://%s/%s/<repo>.git \"$HOME/src/<repo>\"`.\n", pr.Host, pr.Owner)
		if pr.Tracking != "" {
			fmt.Fprintf(&b, "Cross-repository work is tracked by a parent issue in `%s/%s`; every PR\n", pr.Owner, pr.Tracking)
			b.WriteString("says `Part of OWNER/REPO#N` for its own child issue.\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}
