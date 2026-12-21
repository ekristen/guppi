package persona

// Variants: a persona launched for one narrow job (Khan's reply boxes, ROLE=
// github-reply) needs little of the persona's prose and few of its skills. A
// variant, keyed by one of its identity's alt_roles, says exactly which shared
// fragments (no implicit ones), instruction files and skills that role's box
// gets. It compiles into dist/<persona>@<role>/ with its own document, roles and
// launch.sh, on that role's forge only, and a launch with that role is the
// variant's.

import (
	"fmt"
	"sort"
	"strings"
)

// variantSpec is one variant in persona.yaml.
type variantSpec struct {
	Extends      []string `yaml:"extends"`
	Instructions []string `yaml:"instructions"`
	Skills       []string `yaml:"skills"`
}

// roleForge is the forge whose identity holds ROLE, or "".
func (p *persona) roleForge(role string) string {
	for _, f := range p.forges() {
		if contains(p.Identity[f].roles(), role) {
			return f
		}
	}
	return ""
}

// dropForeignVariants leaves out the variants for a forge the persona has no
// identity on (a role is named for its forge: github-reply is GitHub's): a
// shipped persona carries a variant for every forge, and a configuration on one
// forge builds only that forge's. A variant on a forge it does act on still has to
// be one of that identity's roles (checkVariants).
func (p *persona) dropForeignVariants() {
	for role := range p.Variants {
		kind, _, _ := strings.Cut(role, "-")
		if _, ok := p.Identity[kind]; !ok && p.roleForge(role) == "" {
			delete(p.Variants, role)
		}
	}
}

// checkVariants: every variant is for an alternate role of one of the persona's
// identities. Not its primary role: every stage box of that identity would be
// the variant. It returns each problem.
func (p *persona) checkVariants() []string {
	var out []string
	for _, role := range sortedVariants(p.Variants) {
		f := p.roleForge(role)
		switch {
		case f == "":
			out = append(out, fmt.Sprintf("variants.%s: no identity has the role %s", role, role))
		case p.Identity[f].Role == role:
			out = append(out, fmt.Sprintf("variants.%s: %s is identity.%s's role; a variant is for one of its "+
				"alt_roles", role, role, f))
		}
	}
	return out
}

// asVariant is persona P as its variant for ROLE: the variant's fragments,
// instructions and skills, and only the identity holding ROLE, with ROLE as its
// only role.
func (p *persona) asVariant(role string) persona {
	spec := p.Variants[role]
	v := *p
	v.variant = role
	v.Extends, v.Instructions, v.Skills = spec.Extends, spec.Instructions, spec.Skills
	v.Variants, v.MCP, v.projects, v.kinds = nil, nil, nil, nil
	f := p.roleForge(role)
	id := *p.Identity[f]
	id.Role, id.AltRoles = role, nil
	v.Identity = map[string]*forgeIdentity{f: &id}
	return v
}

// withoutVariantRoles is persona P whose identities' alt_roles leave out the roles
// its variants are for: those launch the variant.
func (p *persona) withoutVariantRoles() persona {
	b := *p
	b.Identity = map[string]*forgeIdentity{}
	for f, id := range p.Identity {
		c := *id
		c.AltRoles = nil
		for _, r := range id.AltRoles {
			if _, ok := p.Variants[r]; !ok {
				c.AltRoles = append(c.AltRoles, r)
			}
		}
		b.Identity[f] = &c
	}
	return b
}

// unit is the name of P's compiled directory: <persona>, or <persona>@<role>.
func (p *persona) unit() string {
	if p.variant == "" {
		return p.Name
	}
	return p.Name + variantSep + p.variant
}

func sortedVariants(m map[string]variantSpec) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
