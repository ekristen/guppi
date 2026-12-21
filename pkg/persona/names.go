package persona

// Names in prose: shipped prose refers to the other stages through placeholders,
// rendered when a persona is compiled, so the names a configuration stages come
// through. {{pm}}, {{researcher}}, {{developer}}, {{reviewer}} and {{qa}} are
// whoever holds that role's stages (pm; research; implement; review; repro and
// qa) in the portfolios the persona holds a stage in: a character by its display
// name ("Garfield"), a role persona by its job ("the reviewer"). Where the
// portfolios disagree it is the most common holder with the rest named: "Bob
// (Howard in private)". {{self}} is the persona itself. A capitalized placeholder
// ({{Pm}}, {{Self}}) starts a sentence. An unknown one is a compile error.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ekristen/guppi/pkg/portfolio"
)

// roleName is one role prose names: the stages it holds, and how a role persona
// of that name is called.
type roleName struct {
	Name         string
	Stages       []string
	Lower, Upper string
}

// RoleNames are the roles prose can name, which are also the shipped role
// personas.
var RoleNames = []roleName{
	{"pm", []string{"pm"}, "the PM", "The PM"},
	{"researcher", []string{"research"}, "the researcher", "The researcher"},
	{"developer", []string{"implement"}, "the developer", "The developer"},
	{"reviewer", []string{"review"}, "the reviewer", "The reviewer"},
	{"qa", []string{"repro", "qa"}, "QA", "QA"},
}

func roleNamed(name string) *roleName {
	for i := range RoleNames {
		if RoleNames[i].Name == name {
			return &RoleNames[i]
		}
	}
	return nil
}

// displayName is how prose calls a persona, lowercase and at a sentence's start:
// its display_name; a role persona (one of RoleNames, from nothing) by its job;
// anyone else by its name, capitalized.
type displayName struct{ lower, upper string }

// displayNames reads every persona's display name from the working directory.
func displayNames() map[string]displayName {
	out := map[string]displayName{}
	for _, n := range personaNames() {
		var meta struct {
			DisplayName string `yaml:"display_name"`
			From        string `yaml:"from"`
		}
		_ = readYAMLLoose(filepath.Join("personas", n, "persona.yaml"), &meta)
		out[n] = nameOf(n, meta.DisplayName, meta.From)
	}
	return out
}

func nameOf(name, display, from string) displayName {
	switch r := roleNamed(name); {
	case display != "":
		return displayName{display, display}
	case r != nil && from == "":
		return displayName{r.Lower, r.Upper}
	default:
		c := strings.ToUpper(name[:1]) + name[1:]
		return displayName{c, c}
	}
}

// ProseName is how prose calls persona NAME, whose persona.yaml has DISPLAY as
// its display_name and FROM as its from: mid-sentence (LOWER) and at a
// sentence's start (UPPER). A character is its display name ("Picard"), a role
// persona its job ("the PM", "The PM"), anyone else its name, capitalized.
func ProseName(name, display, from string) (lower, upper string) {
	if name == "" {
		return "", ""
	}
	n := nameOf(name, display, from)
	return n.lower, n.upper
}

// placeholderValues are the values of every placeholder for persona NAME, which
// holds stages in the portfolios MEMBER (every portfolio, when none).
func placeholderValues(name string, pfs map[string]*portfolio.Portfolio, order, member []string,
	names map[string]displayName) map[string]string {
	if len(member) == 0 {
		member = order
	}
	self, ok := names[name]
	if !ok {
		self = nameOf(name, "", "")
	}
	vals := map[string]string{"self": self.lower, "Self": self.upper}
	for _, r := range RoleNames {
		lower, upper := holderName(r, pfs, member, names)
		vals[r.Name] = lower
		vals[strings.ToUpper(r.Name[:1])+r.Name[1:]] = upper
	}
	return vals
}

// holderName is how prose calls whoever holds role R's stages across the
// portfolios IN.
func holderName(r roleName, pfs map[string]*portfolio.Portfolio, in []string,
	names map[string]displayName) (lower, upper string) {
	var holders []string
	where := map[string][]string{}
	for _, pn := range in {
		pf := pfs[pn]
		if pf == nil {
			continue
		}
		for _, st := range r.Stages {
			h := pf.Who(st)
			if h == "" || contains(where[h], pn) {
				continue
			}
			if len(where[h]) == 0 {
				holders = append(holders, h)
			}
			where[h] = append(where[h], pn)
		}
	}
	call := func(h string) displayName {
		if n, ok := names[h]; ok {
			return n
		}
		return nameOf(h, "", "")
	}
	switch len(holders) {
	case 0:
		return r.Lower, r.Upper
	case 1:
		n := call(holders[0])
		return n.lower, n.upper
	}
	// The one holding it in the most portfolios first; the rest by where.
	sort.SliceStable(holders, func(i, j int) bool { return len(where[holders[i]]) > len(where[holders[j]]) })
	var rest []string
	for _, h := range holders[1:] {
		rest = append(rest, fmt.Sprintf("%s in %s", call(h).lower, strings.Join(where[h], ", ")))
	}
	tail := " (" + strings.Join(rest, "; ") + ")"
	first := call(holders[0])
	return first.lower + tail, first.upper + tail
}

// placeholderRe matches a placeholder: a lowercase or capitalized word in double
// braces. An all-caps one ({{OWNER}}) is a template's own and left alone.
var placeholderRe = regexp.MustCompile(`\{\{([a-z]+|[A-Z][a-z]+)\}\}`)

// renderNames is TEXT with its placeholders filled from VALS; an unknown one is an
// error.
func renderNames(text string, vals map[string]string) (string, error) {
	var unknown []string
	out := placeholderRe.ReplaceAllStringFunc(text, func(m string) string {
		key := m[2 : len(m)-2]
		if v, ok := vals[key]; ok {
			return v
		}
		if !contains(unknown, m) {
			unknown = append(unknown, m)
		}
		return m
	})
	if len(unknown) > 0 {
		return "", fmt.Errorf("unknown placeholder %s (known: {{self}}, {{pm}}, {{researcher}}, {{developer}}, "+
			"{{reviewer}}, {{qa}}, each also capitalized)", strings.Join(unknown, ", "))
	}
	return out, nil
}
