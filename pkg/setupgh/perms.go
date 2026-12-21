// Package setupgh creates a GitHub portfolio's Apps through GitHub's App manifest
// flow (`guppi setup github`): one App per persona holding a stage, and the
// dispatcher's, each with no more permission than its boxes' discobox roles let
// them use, its key written to .keys/ and its identity to the configuration.
package setupgh

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// route is the part of a discobox role route that says what it reaches.
type route struct {
	Hosts   []string `json:"hosts"`
	Paths   []string `json:"paths"`
	Methods []string `json:"methods"`
	Blocked bool     `json:"blocked"`
	GraphQL *struct {
		Operations []string `json:"operations"`
		Fields     []string `json:"fields"`
	} `json:"graphql"`
}

// Perms is an App's repository permissions: name -> read or write.
type Perms map[string]string

func (p Perms) add(name, level string) {
	if p[name] != "write" {
		p[name] = level
	}
}

func (p Perms) merge(q Perms) {
	for k, v := range q {
		p.add(k, v)
	}
}

// String is "contents=read issues=write ...", sorted.
func (p Perms) String() string {
	var out []string
	for k, v := range p {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// mutationPerm is the permission a GraphQL mutation a role allows needs.
var mutationPerm = map[string][2]string{
	"markPullRequestReadyForReview": {"pull_requests", "write"},
}

// DispatcherPerms is what guppi itself does as the dispatcher's App: label,
// comment on and file issues (the inbox's records, CI failures), request
// reviews, read checks and workflow runs, and merge. Its everyday token is
// capped at contents read (github.App.ReadContents); a merge mints its own
// token for contents, and workflows when the PR changes .github/workflows/.
var DispatcherPerms = Perms{
	"metadata": "read", "issues": "write", "pull_requests": "write", "contents": "write",
	"workflows": "write", "checks": "read", "statuses": "read", "actions": "read",
}

// RolePerms is the permissions a discobox role's routes need on GitHub. A route
// it can't place is an error, so a new route in a role is never granted, or
// left out, unseen.
func RolePerms(data []byte) (Perms, error) {
	var role struct {
		Routes []route `json:"routes"`
	}
	if err := json.Unmarshal(data, &role); err != nil {
		return nil, err
	}
	out := Perms{"metadata": "read"}
	var unknown []string
	for _, r := range role.Routes {
		if r.Blocked {
			continue
		}
		for _, h := range r.Hosts {
			switch h {
			case "api.githubcopilot.com":
				continue // the GitHub MCP server, on the same token: its calls are the API's
			case "github.com":
				gitPerms(out, r)
				continue
			case "api.github.com":
			default:
				unknown = append(unknown, h)
				continue
			}
			if r.GraphQL != nil {
				if slicesHas(r.GraphQL.Operations, "mutation") {
					for _, f := range r.GraphQL.Fields {
						p, ok := mutationPerm[f]
						if !ok {
							unknown = append(unknown, "graphql mutation "+f)
							continue
						}
						out.add(p[0], p[1])
					}
				}
				continue
			}
			for _, p := range r.Paths {
				if err := apiPerms(out, p, methods(r)); err != nil {
					unknown = append(unknown, err.Error())
				}
			}
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("no App permission known for %s", strings.Join(unknown, ", "))
	}
	return out, nil
}

func methods(r route) []string {
	if len(r.Methods) == 0 {
		return []string{"GET", "POST"} // git's, on github.com
	}
	return r.Methods
}

func slicesHas(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

// gitPerms: fetching needs contents read; a route that allows every method on
// the repository's git paths pushes, which needs contents write.
func gitPerms(out Perms, r route) {
	if len(r.Methods) == 0 {
		for _, p := range r.Paths {
			if strings.HasSuffix(p, "/**") {
				out.add("contents", "write")
				return
			}
		}
	}
	out.add("contents", "read")
}

// apiPerms adds what one API path pattern, with METHODS, needs.
func apiPerms(out Perms, p string, ms []string) error {
	write := false
	for _, m := range ms {
		if m != "GET" && m != "HEAD" {
			write = true
		}
	}
	level := "read"
	if write {
		level = "write"
	}
	seg := strings.Split(strings.TrimPrefix(p, "/"), "/")
	switch {
	case p == "/search/issues":
		out.add("issues", "read")
		out.add("pull_requests", "read")
		return nil
	case p == "/installation/repositories" || (len(seg) == 3 && (seg[0] == "orgs" || seg[0] == "users") && seg[2] == "repos"):
		return nil // metadata
	case p == "/repos/**" && !write:
		out.add("contents", "read")
		out.add("issues", "read")
		out.add("pull_requests", "read")
		out.add("checks", "read")
		out.add("statuses", "read")
		return nil
	case seg[0] != "repos" || len(seg) < 3:
		return fmt.Errorf("%s %s", strings.Join(ms, ","), p)
	}
	if !write && (len(seg) == 3 || (len(seg) == 4 && seg[3] == "**")) {
		// The repository and everything under it, to read.
		out.add("contents", "read")
		out.add("issues", "read")
		out.add("pull_requests", "read")
		if len(seg) == 4 {
			out.add("checks", "read")
			out.add("statuses", "read")
		}
		return nil
	}
	if len(seg) < 4 {
		return fmt.Errorf("%s %s", strings.Join(ms, ","), p)
	}
	switch seg[3] {
	case "issues", "milestones":
		out.add("issues", level)
	case "pulls":
		// A PR's comments and replies are pull_requests; so are new PRs.
		out.add("pull_requests", level)
	default:
		return fmt.Errorf("%s %s", strings.Join(ms, ","), p)
	}
	return nil
}

// PersonaPerms is the union of what PERSONA's GitHub roles in the compiled
// build DIST need for PORTFOLIO: its own and its variants'.
func PersonaPerms(dist, persona, portfolio string) (Perms, []string, error) {
	out := Perms{"metadata": "read"}
	var roles []string
	dirs, _ := filepath.Glob(filepath.Join(dist, persona+"@*"))
	dirs = append([]string{filepath.Join(dist, persona)}, dirs...)
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "roles", portfolio, "github-*.json"))
		for _, f := range files {
			data, err := os.ReadFile(f) //nolint:gosec // the compiled build
			if err != nil {
				return nil, nil, err
			}
			p, err := RolePerms(data)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", f, err)
			}
			out.merge(p)
			roles = append(roles, strings.TrimSuffix(path.Base(f), ".json"))
		}
	}
	if len(roles) == 0 {
		return nil, nil, fmt.Errorf("%s holds no GitHub role for portfolio %s in %s (compile first)", persona, portfolio, dist)
	}
	sort.Strings(roles)
	return out, roles, nil
}
