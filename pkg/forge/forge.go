// Package forge reads forges/<name>.yaml: the forges the configuration works on.
// A forge's kind (github, forgejo) is code: its API shape, its URLs, how it
// merges. Which forges exist, and where, is configuration.
package forge

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kinds are the forge kinds guppi knows.
var Kinds = []string{"github", "forgejo"}

// Dir is where forges live under the configuration.
const Dir = "forges"

// Forge is forges/<name>.yaml.
type Forge struct {
	// Name is the file's name; a name: key, when the file has one, must say the same.
	Name string `yaml:"name"`
	Kind string `yaml:"kind"` // github or forgejo
	// Host is the web and git host: github.com, forge.example.com. Left
	// out on a github forge, github.com.
	Host string `yaml:"host"`
	// APIHost is the API's host; left out, the kind's: api.<host> for GitHub, the
	// host itself for Forgejo.
	APIHost string `yaml:"api_host,omitempty"`
}

// API is the forge's API base URL: Forgejo's is under /api/v1; GitHub's is its
// API host, or, on GitHub Enterprise Server (the API on the web host), /api/v3.
func (f *Forge) API() string {
	switch {
	case f.Kind == "forgejo":
		return "https://" + f.APIHost + "/api/v1"
	case f.APIHost == f.Host:
		return "https://" + f.APIHost + "/api/v3"
	}
	return "https://" + f.APIHost
}

// MergeMethod is the HTTP method a pull request merges with: GitHub PUTs,
// Forgejo POSTs.
func (f *Forge) MergeMethod() string {
	if f.Kind == "github" {
		return "PUT"
	}
	return "POST"
}

// Load reads forge NAME under ROOT.
func Load(root, name string) (*Forge, error) {
	f, problems := load(root, name)
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s: %s", filepath.Join(Dir, name+".yaml"), strings.Join(problems, "; "))
	}
	return f, nil
}

// All is every forge under ROOT, by name, and the problems of those that don't
// load, each naming its file.
func All(root string) ([]*Forge, []string) {
	entries, err := os.ReadDir(filepath.Join(root, Dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	var out []*Forge
	var problems []string
	hosts := map[string]string{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".yaml")
		if e.IsDir() || !ok {
			continue
		}
		f, ps := load(root, name)
		for _, p := range ps {
			problems = append(problems, filepath.Join(Dir, e.Name())+": "+p)
		}
		if len(ps) > 0 {
			continue
		}
		if other, ok := hosts[f.Host]; ok {
			problems = append(problems, fmt.Sprintf("%s: host %s is forge %s's too", filepath.Join(Dir, e.Name()),
				f.Host, other))
			continue
		}
		hosts[f.Host] = f.Name
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, problems
}

// ByHost is the forge of KIND at HOST among FORGES, or nil.
func ByHost(forges []*Forge, kind, host string) *Forge {
	for _, f := range forges {
		if f.Kind == kind && f.Host == host {
			return f
		}
	}
	return nil
}

func load(root, name string) (*Forge, []string) {
	data, err := os.ReadFile(filepath.Join(root, Dir, name+".yaml"))
	if err != nil {
		return nil, []string{err.Error()}
	}
	var f Forge
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, []string{err.Error()}
	}
	var problems []string
	if f.Name != "" && f.Name != name {
		problems = append(problems, fmt.Sprintf("name %q does not match the file name", f.Name))
	}
	f.Name = name
	if f.Host == "" && f.Kind == "github" {
		f.Host = "github.com"
	}
	if !slices.Contains(Kinds, f.Kind) {
		problems = append(problems, fmt.Sprintf("kind %q is not one of %s", f.Kind, strings.Join(Kinds, ", ")))
	}
	for field, h := range map[string]string{"host": f.Host, "api_host": f.APIHost} {
		if strings.ContainsAny(h, "/: ") || (field == "host" && h == "") {
			problems = append(problems, fmt.Sprintf("%s %q must be a host name", field, h))
		}
	}
	if f.APIHost == "" {
		f.APIHost = f.Host
		if f.Kind == "github" {
			f.APIHost = "api." + f.Host
		}
	}
	return &f, problems
}

// An identity (a persona's account on a forge of one kind) names its host, the
// discobox secret holding its token, and the variable the token is in, only when
// they differ from these defaults.

// DefaultHost is the host of the one forge of KIND under ROOT: an identity that
// names no host is on it. With none or several of that kind, an identity must
// name its host.
func DefaultHost(root, kind string) (string, error) {
	forges, _ := All(root)
	var hosts []string
	for _, f := range forges {
		if f.Kind == kind {
			hosts = append(hosts, f.Host)
		}
	}
	if len(hosts) != 1 {
		return "", fmt.Errorf("%d %s forges in %s/, so a %s identity must name its host", len(hosts), kind, Dir, kind)
	}
	return hosts[0], nil
}

// DefaultSecret is the discobox secret a persona's token on a forge of KIND is
// in: <persona>-<kind>, such as bob-github.
func DefaultSecret(persona, kind string) string { return persona + "-" + kind }

// DefaultTokenEnv is the variable a box gets its token on a forge of KIND in:
// GH_TOKEN, which gh reads, or FORGEJO_TOKEN.
func DefaultTokenEnv(kind string) string {
	if kind == "github" {
		return "GH_TOKEN"
	}
	return strings.ToUpper(kind) + "_TOKEN"
}
