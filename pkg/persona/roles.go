package persona

// Portfolio roles: a role in roles/ is a template for a forge capability, and may
// name the portfolio's owner as ${owner}. The compile renders each role a
// persona's identity holds for each portfolio it holds a stage in, with the owner
// filled in, into dist/<persona>/roles/<portfolio>/<role>.json, and a box is
// launched with the role of its item's portfolio. A persona with no stage in a
// portfolio gets no role for it: that is what keeps, say, a lab developer out of
// the private portfolio's owner on a forge both share.
//
// The other ${...} parameters (repo, issue, inbox, notes) stay: discobox fills them
// when a box is launched.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ekristen/guppi/pkg/portfolio"
)

// variantSep joins a persona's name and a role in the name of the persona's
// variant for that role: dist/khan@github-reply/.
const variantSep = "@"

// ownerParam is the role parameter the compile fills with the portfolio's owner.
const ownerParam = "owner"

// manifestFile, in a persona's dist directory, says which portfolios it holds a
// stage in, on which forge and under which owner: what a launch picks the role by.
const manifestFile = "portfolios.json"

// heldPortfolio is a portfolio a persona holds a stage in, as a launch needs it.
type heldPortfolio struct {
	Forge string `json:"forge"` // the forge's kind: the key of the identity used there
	Owner string `json:"owner"`
}

// reservedPortfolioNames can't name a portfolio: its roles directory would be
// another's.
var reservedPortfolioNames = []string{"projects"}

// heldPortfolios is, for persona P, every portfolio in MEMBER (the ones it holds a
// stage in) on a forge where it has an identity, by name.
func heldPortfolios(p *persona, pfs map[string]*portfolio.Portfolio, member []string) (map[string]heldPortfolio, error) {
	out := map[string]heldPortfolio{}
	for _, n := range member {
		pf := pfs[n]
		if contains(reservedPortfolioNames, n) {
			return nil, fmt.Errorf("portfolios/%s.yaml: %q can't name a portfolio", n, n)
		}
		id := p.Identity[pf.Kind]
		if id == nil || id.Host != pf.Host {
			continue // portfolio.Load reports a stage held without an identity there
		}
		out[n] = heldPortfolio{Forge: pf.Kind, Owner: pf.Owner}
	}
	return out, nil
}

// portfolioRoles renders every role of persona P's identities for each portfolio
// it holds (HELD), keyed by their path under its dist directory
// (roles/<portfolio>/<role>.json), and returns each role's parameters as a launch
// fills them: the template's, but the owner.
func portfolioRoles(p *persona, held map[string]heldPortfolio) (files map[string][]byte,
	params map[string][]string, err error) {
	files, params = map[string][]byte{}, map[string][]string{}
	for _, n := range sortedHeld(held) {
		h := held[n]
		id := p.Identity[h.Forge]
		for _, role := range id.roles() {
			data, err := os.ReadFile(filepath.Join(rolesDir, role+".json"))
			if err != nil {
				return nil, nil, fmt.Errorf("identity.%s role: %w", h.Forge, err)
			}
			out, ps, err := renderRole(data, n, h.Owner)
			if err != nil {
				return nil, nil, fmt.Errorf("role %q: %w", role, err)
			}
			files[filepath.Join("roles", n, role+".json")] = out
			params[role] = ps
		}
	}
	return files, params, nil
}

// renderRole is role DATA for portfolio NAME: every ${owner} is OWNER, and owner
// is no longer a parameter. It returns the role and its remaining parameters,
// sorted.
func renderRole(data []byte, name, owner string) (role []byte, params []string, err error) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, nil, err
	}
	if literal(owner) != nil {
		return nil, nil, fmt.Errorf("owner %q is no path segment", owner)
	}
	filled := fillOwner(doc, owner).(map[string]any)
	if ps, ok := filled["parameters"].(map[string]any); ok {
		delete(ps, ownerParam)
		for k := range ps {
			params = append(params, k)
		}
	}
	sort.Strings(params)
	if d, ok := filled["description"].(string); ok {
		filled["description"] = d + fmt.Sprintf(" Compiled by guppi for portfolio %s: owner %s.", name, owner)
	}
	return mustJSON(filled), params, nil
}

// fillOwner is V with every ${owner} in its strings OWNER.
func fillOwner(v any, owner string) any {
	switch x := v.(type) {
	case string:
		return strings.ReplaceAll(x, "${"+ownerParam+"}", owner)
	case []any:
		for i := range x {
			x[i] = fillOwner(x[i], owner)
		}
	case map[string]any:
		for k := range x {
			x[k] = fillOwner(x[k], owner)
		}
	}
	return v
}

func sortedHeld(held map[string]heldPortfolio) []string {
	names := make([]string, 0, len(held))
	for n := range held {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// heldOn is the portfolios in HELD on forge kind FORGE, sorted.
func heldOn(held map[string]heldPortfolio, forge string) []string {
	var out []string
	for _, n := range sortedHeld(held) {
		if held[n].Forge == forge {
			out = append(out, n)
		}
	}
	return out
}

// readManifest is the portfolios a compiled persona (its dist directory DIR)
// holds, by name.
func readManifest(dir string) (map[string]heldPortfolio, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifestFile)) //nolint:gosec // the persona's compiled directory
	if err != nil {
		return nil, fmt.Errorf("%s is not compiled by this guppi (guppi personas compile): %w", dir, err)
	}
	var m map[string]heldPortfolio
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, manifestFile), err)
	}
	return m, nil
}
