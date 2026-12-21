package dispatch

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/github"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// Finding is one line of guppi doctor: ok, warn or FAIL (or fixed, from guppi secrets --fix), and what.
type Finding struct {
	Level string
	Text  string
}

// Doctor checks, read only, that the portfolio can run: every account of its
// roster has a token, what each one reaches, the repositories in scope, the
// inbox, and, for REPOS (every one in scope when none), the labels and which
// stage holders can't work there.
func (d *Dispatcher) Doctor(ctx context.Context, repos []string) []Finding {
	var out []Finding
	add := func(level, format string, a ...any) { out = append(out, Finding{level, fmt.Sprintf(format, a...)}) }
	p := d.P
	add("ok", "portfolio %s: %s forge %s, owner %s, inbox %s, dispatcher %s (%s)", p.Name, p.Kind, p.Host, p.Owner,
		p.Inbox, p.Dispatcher, p.Login(p.Dispatcher))

	// Who: the dispatcher and each stage's persona, and what each reaches.
	who := []string{p.Dispatcher}
	stages := map[string][]string{}
	for _, st := range portfolio.StageNames {
		if _, ok := p.Stages[st]; !ok || st == portfolio.MergeStage {
			continue
		}
		name := p.Stages[st].Persona
		if !slices.Contains(who, name) {
			who = append(who, name)
		}
		stages[name] = append(stages[name], st)
	}
	// guppi writes, and merges, as the dispatcher alone: that one needs a token
	// here. The personas' boxes get theirs from discobox secrets; an App guppi
	// knows of is still asked what it reaches.
	writes := map[string]bool{p.Dispatcher: true}
	gh, _ := forgeapi.Unwrap(d.F).(*github.Client)
	reach := map[string][]string{} // who -> the repositories its App reaches
	for _, w := range who {
		role := "dispatcher, merge"
		if w != p.Dispatcher {
			role = strings.Join(stages[w], ", ")
		}
		miss := "warn"
		if writes[w] {
			miss = "FAIL"
		}
		switch {
		case gh != nil && p.Apps[w] != "":
			rs, err := gh.InstalledRepos(ctx, p.Owner, w)
			if err != nil {
				add(miss, "%s (%s): App %s: %v", w, role, p.Apps[w], err)
				continue
			}
			reach[w] = rs
			add("ok", "%s (%s): App %s mints a token; installed on %d of %s's repositories; may %s", w, role,
				p.Apps[w], len(rs), p.Owner, strings.Join(d.minter.Permissions(w, p.Owner), " "))
			if w == p.Dispatcher {
				if g := d.minter.Grants(w, p.Owner); g["contents"] != "write" {
					add("FAIL", "%s (merge): its App may not write contents (%s), so it can't merge: give the App "+
						"Contents: read and write; its everyday token stays at read, each merge mints its own", w,
						orNone(g["contents"]))
				} else {
					add("ok", "%s (merge): its App may write contents; its everyday token reads them, each merge "+
						"mints a token for that repository's contents alone and revokes it", w)
				}
				if g := d.minter.Grants(w, p.Owner); g["workflows"] != "write" {
					add("warn", "%s (merge): its App may not write workflows (%s), so GitHub refuses its merge of a "+
						"PR that changes .github/workflows/ (the operator merges those): give the App Workflows: "+
						"read and write; only such a merge's token asks for it", w, orNone(g["workflows"]))
				} else {
					add("ok", "%s (merge): its App may write workflows; only the token of a merge whose PR "+
						"changes .github/workflows/ asks for it", w)
				}
			}
		case !writes[w]:
			if p.Kind == "github" {
				add("warn", "%s (%s): no app: in its GitHub identity, so where it is installed is not checked", w, role)
			}
		default:
			path := config.KeyPath(p.Kind + "-" + w + "-token")
			if _, err := os.Stat(path); err != nil {
				add("FAIL", "%s (%s): guppi writes as it, and it has no App and no token file %s", w, role, path)
				continue
			}
			add("ok", "%s (%s): token file %s", w, role, path)
		}
	}

	// Each persona's boxes hold discobox secrets: their forge credential (which
	// guppi fills, on GitHub, from the persona's App) and any signing key.
	if d.D != nil {
		out = append(out, d.Secrets(ctx, false)...)
	}

	scope, err := d.Repos(ctx)
	if err != nil {
		add("FAIL", "the repositories in scope: %v", err)
		return out
	}
	sort.Strings(scope)
	switch {
	case len(scope) == 0:
		add("warn", "no repositories in scope: install %s's App on the ones to dispatch", p.Dispatcher)
	case len(scope) <= 20:
		add("ok", "in scope (%d): %s", len(scope), strings.Join(scope, " "))
	default:
		add("ok", "in scope: %d repositories", len(scope))
	}
	if _, err := d.F.Repo(ctx, p.Owner, p.Inbox); err != nil {
		add("FAIL", "inbox %s/%s: %v", p.Owner, p.Inbox, err)
	} else {
		add("ok", "inbox %s/%s is reachable", p.Owner, p.Inbox)
	}
	// Private notes: every stage holder's box comments on the item's notes in the
	// inbox, so its App must be installed there too.
	if p.PrivateNotes && gh != nil {
		for _, w := range who[1:] {
			rs, ok := reach[w]
			switch {
			case !ok:
			case slices.Contains(rs, p.Inbox):
				add("ok", "%s: its App reaches the inbox, for the items' private notes", w)
			default:
				add("FAIL", "%s: private notes are on, and its App is not installed on %s/%s: install it there "+
					"(issues write), or its notes are refused", w, p.Owner, p.Inbox)
			}
		}
	}

	if len(repos) == 0 {
		repos = scope
	}
	want, err := Vocabulary()
	if err != nil {
		add("FAIL", "the label vocabulary: %v", err)
	}
	for _, r := range repos {
		if !slices.Contains(scope, r) {
			add("FAIL", "%s: not in scope (%s's App is not installed on it, or it is archived)", r, p.Dispatcher)
			continue
		}
		var missing []string
		for _, w := range who[1:] {
			if rs, ok := reach[w]; ok && !slices.Contains(rs, r) {
				missing = append(missing, fmt.Sprintf("%s (%s)", w, strings.Join(stages[w], ", ")))
			}
		}
		if len(missing) > 0 {
			add("warn", "%s: not installed for %s", r, strings.Join(missing, ", "))
		}
		if want == nil {
			continue
		}
		diff, err := d.DiffLabels(ctx, r, want)
		if err != nil {
			add("FAIL", "%s: labels: %v", r, err)
			continue
		}
		if len(diff.Missing)+len(diff.Differ) == 0 {
			add("ok", "%s: every label of the vocabulary (%d of its own besides)", r, len(diff.Extra))
		} else {
			add("warn", "%s: labels: %d missing, %d differ (guppi labels %s)", r, len(diff.Missing), len(diff.Differ), r)
		}
	}
	return out
}

// AppToken is a fresh installation token of WHO's GitHub App on the portfolio's
// owner: for a box's discobox secret, until discobox mints App tokens itself.
func (d *Dispatcher) AppToken(ctx context.Context, who string) (string, error) {
	if d.P.Kind != "github" || d.P.Apps[who] == "" {
		return "", fmt.Errorf("%s has no GitHub App in portfolio %s", who, d.P.Name)
	}
	if d.minter == nil {
		d.appTokens(d.P)
	}
	return d.minter.Token(ctx, who, d.P.Owner)
}

// selfPath is this guppi binary's path, for a command discobox runs.
func selfPath() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return "guppi"
}
