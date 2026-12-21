package dispatch

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// The kinds of discobox secret a portfolio's boxes hold.
const (
	// SecretApp is filled from the persona's GitHub App by `guppi token`: guppi
	// creates it and keeps its routes and refresh command right.
	SecretApp = "app"
	// SecretToken is a forge token a person makes for the persona's account:
	// guppi can only say it is missing.
	SecretToken = "token"
	// SecretSigning is a commit signing key, made and registered by a person.
	SecretSigning = "signing"
	// SecretGrant is one a repository's grant binds (portfolio.Grant), made by a
	// person: guppi can only say it is missing.
	SecretGrant = "grant"
)

// appSecretTTL is how long an App token secret's value is used before discobox
// asks guppi for a new one: under the token's hour, with room to spare.
const (
	appSecretTTL        = "50m"
	appSecretTTLSeconds = 3000
)

// SecretNeed is one discobox secret the portfolio's boxes hold.
type SecretNeed struct {
	Name    string
	Persona string // for SecretGrant, who it is for: repo and stages
	Kind    string
	// For SecretApp, what guppi creates.
	Want discobox.RefreshSecret
}

// stagePersonas is each persona holding a stage of the portfolio, in stage order.
func stagePersonas(p *portfolio.Portfolio) []string {
	var who []string
	for _, st := range portfolio.StageNames {
		s, ok := p.Stages[st]
		if !ok || st == portfolio.MergeStage || slices.Contains(who, s.Persona) {
			continue
		}
		who = append(who, s.Persona)
	}
	return who
}

// SecretNeeds is every discobox secret the portfolio's stage holders' boxes
// hold: each persona's forge credential, the signing key of those that sign, and
// each secret a repository's grant binds.
func (d *Dispatcher) SecretNeeds() []SecretNeed {
	p := d.P
	var out []SecretNeed
	for _, w := range stagePersonas(p) {
		if sec := p.Secrets[w]; sec != "" {
			n := SecretNeed{Name: sec, Persona: w, Kind: SecretToken}
			if p.Kind == "github" && p.Apps[w] != "" {
				n.Kind = SecretApp
				n.Want = discobox.RefreshSecret{
					Name:    sec,
					Routes:  []string{"api.github.com", "api.githubcopilot.com", "github.com/" + p.Owner + "/**"},
					Refresh: fmt.Sprintf("%s --portfolio %s token %s", selfPath(), p.Name, w),
					TTL:     appSecretTTL,
				}
			}
			out = append(out, n)
		}
		if k := p.SigningKeys[w]; k != "" {
			out = append(out, SecretNeed{Name: k, Persona: w, Kind: SecretSigning})
		}
	}
	repos := make([]string, 0, len(p.Repos))
	for r := range p.Repos {
		repos = append(repos, r)
	}
	slices.Sort(repos)
	for _, r := range repos {
		for _, g := range p.Repos[r].Grants {
			vars := make([]string, 0, len(g.Secrets))
			for v := range g.Secrets {
				vars = append(vars, v)
			}
			slices.Sort(vars)
			for _, v := range vars {
				who := fmt.Sprintf("%s/%s %s", p.Owner, r, strings.Join(g.Stages, ","))
				out = append(out, SecretNeed{Name: g.Secrets[v], Persona: who, Kind: SecretGrant})
			}
		}
	}
	return out
}

// Secrets checks each secret the portfolio needs against discobox. With fix,
// it creates a missing App secret and corrects one whose routes, refresh
// command or TTL have drifted, each reported at level "fixed"; it never touches
// a secret guppi doesn't fill, and never handles a value.
func (d *Dispatcher) Secrets(ctx context.Context, fix bool) []Finding {
	var out []Finding
	add := func(level, format string, a ...any) { out = append(out, Finding{level, fmt.Sprintf(format, a...)}) }
	if d.D == nil {
		return []Finding{{"warn", "discobox secrets: no discobox client"}}
	}
	have, err := d.D.Secrets(ctx)
	if err != nil {
		return []Finding{{"FAIL", fmt.Sprintf("discobox secrets: %v", err)}}
	}
	byName := map[string]discobox.Secret{}
	for _, s := range have {
		byName[s.Name] = s
	}
	for _, n := range d.SecretNeeds() {
		s, exists := byName[n.Name]
		switch n.Kind {
		case SecretToken:
			if exists {
				add("ok", "%s: discobox secret %s exists (a %s token, kept by hand)", n.Persona, n.Name, d.P.Kind)
			} else {
				add("FAIL", "%s: no discobox secret %s. guppi can't mint a %s token: make one for %s on %s and "+
					"add it with discobox secret create --name %s", n.Persona, n.Name, d.P.Kind, d.P.Login(n.Persona),
					d.P.Host, n.Name)
			}
		case SecretGrant:
			if exists {
				add("ok", "%s: discobox secret %s exists (a grant, kept by hand)", n.Persona, n.Name)
			} else {
				add("FAIL", "%s: no discobox secret %s, which the repository's grant binds: create it with "+
					"discobox secret create --name %s, or remove the grant", n.Persona, n.Name, n.Name)
			}
		case SecretSigning:
			if exists {
				add("ok", "%s: signing key %s exists", n.Persona, n.Name)
			} else {
				add("FAIL", "%s: no signing key secret %s. guppi doesn't make keys: generate one, register it on %s "+
					"as %s's signing key, and add it with discobox secret create --name %s --allow-raw", n.Persona,
					n.Name, d.P.Host, d.P.Login(n.Persona), n.Name)
			}
		case SecretApp:
			switch {
			case !exists && fix:
				if err := d.D.CreateRefreshSecret(ctx, n.Want); err != nil {
					add("FAIL", "%s: creating discobox secret %s: %v", n.Persona, n.Name, err)
				} else {
					add("fixed", "%s: created discobox secret %s; its value comes from its App", n.Persona, n.Name)
				}
			case !exists:
				add("FAIL", "%s: no discobox secret %s (guppi secrets --fix creates it)", n.Persona, n.Name)
			case !isGuppiToken(s.RefreshCommand):
				add("FAIL", "%s: discobox secret %s is not filled by guppi token (refresh command %q); guppi "+
					"leaves it alone: remove it, or give the identity another secret name", n.Persona, n.Name,
					strings.Join(s.RefreshCommand, " "))
			default:
				drift := appDrift(s, n.Want)
				switch {
				case len(drift) == 0:
					add("ok", "%s: discobox secret %s exists; guppi refills it at each launch", n.Persona, n.Name)
				case fix:
					if err := d.D.UpdateRefreshSecret(ctx, n.Want); err != nil {
						add("FAIL", "%s: correcting discobox secret %s (%s): %v", n.Persona, n.Name,
							strings.Join(drift, "; "), err)
					} else {
						add("fixed", "%s: corrected discobox secret %s: %s", n.Persona, n.Name, strings.Join(drift, "; "))
					}
				default:
					add("warn", "%s: discobox secret %s has drifted: %s (guppi secrets --fix corrects it)",
						n.Persona, n.Name, strings.Join(drift, "; "))
				}
			}
		}
	}
	return out
}

// isGuppiToken: the refresh command is a guppi's `--portfolio NAME token WHO`,
// known by its arguments, since the binary may have any name.
func isGuppiToken(cmd []string) bool {
	n := len(cmd)
	return n >= 5 && cmd[n-4] == "--portfolio" && cmd[n-2] == "token"
}

// appDrift is how S differs from what guppi would create. Another guppi binary
// in the refresh command is fine while it exists; its arguments must match.
func appDrift(s discobox.Secret, want discobox.RefreshSecret) []string {
	var drift []string
	var got []string
	for _, r := range s.Routes {
		got = append(got, r.String())
	}
	w := slices.Clone(want.Routes)
	slices.Sort(got)
	slices.Sort(w)
	if !slices.Equal(got, w) {
		drift = append(drift, fmt.Sprintf("routes %s, want %s", strings.Join(got, " "), strings.Join(w, " ")))
	}
	wantCmd := strings.Fields(want.Refresh)
	switch {
	case !slices.Equal(s.RefreshCommand[1:], wantCmd[1:]):
		drift = append(drift, fmt.Sprintf("refresh command %q, want %q", strings.Join(s.RefreshCommand, " "),
			want.Refresh))
	case !executable(s.RefreshCommand[0]):
		drift = append(drift, fmt.Sprintf("refresh command's %s is not an executable here", s.RefreshCommand[0]))
	}
	if s.TTLSeconds != appSecretTTLSeconds {
		drift = append(drift, fmt.Sprintf("ttl %ds, want %s", s.TTLSeconds, appSecretTTL))
	}
	return drift
}

func executable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}
