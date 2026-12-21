package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
)

// Vocabulary is the labels every repository of a portfolio has: roles/labels.json
// in the installed build's snapshot (each label's description says what it means).
func Vocabulary() ([]forgeapi.Label, error) {
	data, err := os.ReadFile(filepath.Join(config.SnapshotDir(), "roles", "labels.json"))
	if err != nil {
		return nil, err
	}
	var ls []forgeapi.Label
	if err := json.Unmarshal(data, &ls); err != nil {
		return nil, fmt.Errorf("roles/labels.json: %w", err)
	}
	return ls, nil
}

// LabelDiff is how one repository's labels stand against the vocabulary.
type LabelDiff struct {
	Repo    string
	Missing []forgeapi.Label // to create
	Differ  []LabelChange    // to fix
	Extra   []string         // the repository's own, left alone
}

// LabelChange is a label the repository has, and what the vocabulary says it is.
type LabelChange struct {
	Have, Want forgeapi.Label
}

// What is how the label differs, in words.
func (c LabelChange) What(exclusive bool) string {
	var out []string
	if !strings.EqualFold(c.Have.Color, c.Want.Color) {
		out = append(out, fmt.Sprintf("color %s -> %s", c.Have.Color, c.Want.Color))
	}
	if c.Have.Description != c.Want.Description {
		out = append(out, "description")
	}
	if c.Have.Name != c.Want.Name {
		out = append(out, fmt.Sprintf("name %s -> %s", c.Have.Name, c.Want.Name))
	}
	if exclusive && c.Have.Exclusive != c.Want.Exclusive {
		out = append(out, fmt.Sprintf("exclusive %v -> %v", c.Have.Exclusive, c.Want.Exclusive))
	}
	return strings.Join(out, ", ")
}

// exclusive is whether the portfolio's forge has exclusive (scoped) labels.
func (d *Dispatcher) exclusive() bool { return d.P.Kind == "forgejo" }

// DiffLabels is how REPO's labels stand against WANT.
func (d *Dispatcher) DiffLabels(ctx context.Context, repo string, want []forgeapi.Label) (*LabelDiff, error) {
	have, err := d.F.Labels(ctx, d.P.Owner, repo)
	if err != nil {
		return nil, err
	}
	byName := map[string]forgeapi.Label{}
	for _, l := range have {
		byName[strings.ToLower(l.Name)] = l
	}
	diff := &LabelDiff{Repo: repo}
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[strings.ToLower(w.Name)] = true
		h, ok := byName[strings.ToLower(w.Name)]
		if !ok {
			diff.Missing = append(diff.Missing, w)
			continue
		}
		if c := (LabelChange{Have: h, Want: w}); c.What(d.exclusive()) != "" {
			diff.Differ = append(diff.Differ, c)
		}
	}
	for _, l := range have {
		if !wanted[strings.ToLower(l.Name)] {
			diff.Extra = append(diff.Extra, l.Name)
		}
	}
	return diff, nil
}

// ApplyLabels creates DIFF's missing labels and fixes the ones that differ, as
// the dispatcher. The repository's own labels are left alone.
func (d *Dispatcher) ApplyLabels(ctx context.Context, diff *LabelDiff) error {
	for _, l := range diff.Missing {
		if err := d.F.CreateLabel(ctx, d.P.Owner, diff.Repo, l); err != nil {
			return fmt.Errorf("%s: create %s: %w", diff.Repo, l.Name, err)
		}
	}
	for _, c := range diff.Differ {
		if err := d.F.EditLabel(ctx, d.P.Owner, diff.Repo, c.Have.Name, c.Want); err != nil {
			return fmt.Errorf("%s: fix %s: %w", diff.Repo, c.Want.Name, err)
		}
	}
	return nil
}
