package dispatch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// labelForge has labels and records what is created and fixed; any other call
// panics (the embedded nil Forge).
type labelForge struct {
	forgeapi.Forge
	have    []forgeapi.Label
	created []string
	fixed   []string
}

func (f *labelForge) Labels(context.Context, string, string) ([]forgeapi.Label, error) {
	return f.have, nil
}
func (f *labelForge) CreateLabel(_ context.Context, _, _ string, l forgeapi.Label) error {
	f.created = append(f.created, l.Name)
	return nil
}
func (f *labelForge) EditLabel(_ context.Context, _, _, name string, l forgeapi.Label) error {
	f.fixed = append(f.fixed, name+"->"+l.Name)
	return nil
}

func TestDiffLabels(t *testing.T) {
	want := []forgeapi.Label{
		{Name: "status/triage", Color: "BFDADC", Description: "Let in.", Exclusive: true},
		{Name: "class/bug", Color: "D73A4A", Description: "Broken.", Exclusive: true},
		{Name: "claimed", Color: "000000", Description: "A box is on it."},
	}
	f := &labelForge{have: []forgeapi.Label{
		{Name: "Status/Triage", Color: "bfdadc", Description: "Let in."}, // case only: the same, on GitHub
		{Name: "class/bug", Color: "ff0000", Description: "Broken."},
		{Name: "wontfix", Color: "ffffff"},
	}}
	for _, kind := range []string{"github", "forgejo"} {
		f.created, f.fixed = nil, nil
		d := &Dispatcher{F: f, P: portfolio.New(portfolio.Portfolio{Name: "oss", Owner: "alice"}, kind, "h", "")}
		diff, err := d.DiffLabels(context.Background(), "libnuke", want)
		require.NoError(t, err)
		assert.Equal(t, []forgeapi.Label{want[2]}, diff.Missing, kind)
		assert.Equal(t, []string{"wontfix"}, diff.Extra, kind)
		var what []string
		for _, c := range diff.Differ {
			what = append(what, c.Want.Name+": "+c.What(d.exclusive()))
		}
		if kind == "github" {
			assert.Equal(t, []string{"status/triage: name Status/Triage -> status/triage", "class/bug: color ff0000 -> D73A4A"}, what)
		} else {
			assert.Equal(t, []string{"status/triage: name Status/Triage -> status/triage, exclusive false -> true",
				"class/bug: color ff0000 -> D73A4A, exclusive false -> true"}, what, "Forgejo has exclusive labels")
		}
		require.NoError(t, d.ApplyLabels(context.Background(), diff))
		assert.Equal(t, []string{"claimed"}, f.created)
		assert.Equal(t, []string{"Status/Triage->status/triage", "class/bug->class/bug"}, f.fixed)
	}
}

// merge.authors are forge logins: bob's PR counts as bob1-alice-dev[bot]'s.
func TestMergeAuthor(t *testing.T) {
	p := portfolio.New(portfolio.Portfolio{Name: "oss", Dispatcher: "guppi"}, "github", "github.com", "")
	p.Accounts = map[string]string{"bob": "bob1-alice-dev[bot]"}
	d := &Dispatcher{P: p}
	authors := []string{"bob1-alice-dev[bot]", "renovate[bot]"}
	assert.True(t, d.mergeAuthor(authors, "bob"))
	assert.True(t, d.mergeAuthor(authors, "renovate[bot]"))
	assert.False(t, d.mergeAuthor(authors, "garfield"))
	assert.False(t, d.mergeAuthor(authors, "stranger"))
	assert.True(t, d.mergeAuthor([]string{"bob"}, "bob1-alice-dev[bot]"), "a persona's name stands for its account")
	assert.False(t, d.mergeAuthor([]string{"bob"}, "garfield-alice[bot]"))
	lab := &Dispatcher{P: portfolio.New(portfolio.Portfolio{Name: "lab"}, "forgejo", "h", "")}
	assert.True(t, lab.mergeAuthor([]string{"bob"}, "bob"), "Forgejo: the login is the name")
}

// The account that merges never merges a PR it wrote, merge.authors or not.
func TestMergesOwn(t *testing.T) {
	p := portfolio.New(portfolio.Portfolio{Name: "oss", Dispatcher: "guppi", DispatcherAccount: "guppi-alice-dev[bot]"},
		"github", "github.com", "")
	d := &Dispatcher{P: p, Who: NewRoster(p)}
	assert.Equal(t, "guppi", d.Who.Merge)
	assert.True(t, d.mergesOwn("guppi"))
	assert.True(t, d.mergesOwn("guppi-alice-dev[bot]"))
	assert.False(t, d.mergesOwn("bob1-alice-dev[bot]"))
}
