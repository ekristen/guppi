package persona

import (
	"slices"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/forge"
)

// forgeHosts are the hosts the role checks look at, from forges/*.yaml: every
// forge's git and API hosts, how each API merges, and the GitHub forges' own.
type forgeHosts struct {
	git, api             []string
	mergeMethod          map[string]string // API host -> the method a merge is
	githubGit, githubAPI []string
}

// checkForges loads forges/*.yaml and every persona identity's forge, and
// returns the hosts the other checks use.
func checkForges(rep *Report) *forgeHosts {
	forges, problems := forge.All(".")
	for _, p := range problems {
		rep.errf("%s", p)
	}
	h := &forgeHosts{mergeMethod: map[string]string{}}
	if len(forges) == 0 && len(problems) == 0 {
		rep.errf("forges/: no forges defined; the role checks need their hosts (guppi config init writes them)")
	}
	for _, f := range forges {
		h.git = append(h.git, f.Host)
		h.api = append(h.api, f.APIHost)
		h.mergeMethod[f.APIHost] = f.MergeMethod()
		if f.Kind == "github" {
			h.githubGit = append(h.githubGit, f.Host)
			h.githubAPI = append(h.githubAPI, f.APIHost)
		}
	}
	if len(forges) > 0 {
		checkIdentities(rep, forges) // with none, the one error above says it all
	}
	return h
}

// checkIdentities: every persona's identity is on a defined forge of its kind.
func checkIdentities(rep *Report, forges []*forge.Forge) {
	for _, path := range glob("personas/*/persona.yaml") {
		var p struct {
			Identity map[string]struct {
				Host string `yaml:"host"`
			} `yaml:"identity"`
		}
		if err := yaml.Unmarshal([]byte(read(path)), &p); err != nil {
			continue // the persona checks report it
		}
		kinds := make([]string, 0, len(p.Identity))
		for k := range p.Identity {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, kind := range kinds {
			host := p.Identity[kind].Host
			if !slices.Contains(forge.Kinds, kind) {
				rep.errf("%s: identity %s is not a forge kind (%v)", path, kind, forge.Kinds)
				continue
			}
			if host == "" {
				h, err := forge.DefaultHost(".", kind)
				if err != nil {
					rep.errf("%s: %v", path, err)
					continue
				}
				host = h
			}
			if forge.ByHost(forges, kind, host) == nil {
				rep.errf("%s: %s identity's host %s is no %s forge in forges/", path, kind, host, kind)
			}
		}
	}
}
