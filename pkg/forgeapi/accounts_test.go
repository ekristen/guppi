package forgeapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stub answers with App logins, as GitHub does.
type stub struct{ Forge }

func (stub) Comments(context.Context, string, string, int) ([]Comment, error) {
	return []Comment{{User: User{Login: "bob-dev[bot]"}}, {User: User{Login: "alice"}}, {User: User{Login: "garfield"}},
		{User: User{Login: "khan"}}}, nil
}

func (stub) Timeline(context.Context, string, string, int) ([]TimelineEvent, error) {
	return []TimelineEvent{{Type: "label", User: User{Login: "guppi-dev[bot]"}}}, nil
}

func (stub) PullRequest(context.Context, string, string, int) (*PullRequest, error) {
	return &PullRequest{User: User{Login: "bob-dev[bot]"}, RequestedReviewers: []User{{Login: "garfield-dev[bot]"}}}, nil
}

func TestWithAccounts(t *testing.T) {
	f := WithAccounts(stub{}, map[string]string{"bob-dev[bot]": "bob", "garfield-dev[bot]": "garfield",
		"guppi-dev[bot]": "guppi", "khan": "khan"})
	cs, err := f.Comments(context.Background(), "o", "r", 1)
	require.NoError(t, err)
	assert.Equal(t, "bob", cs[0].User.Login)
	assert.Equal(t, "alice", cs[1].User.Login, "a person keeps their login")
	assert.Equal(t, "garfield[outside]", cs[2].User.Login, "a person who spells a persona's name can't pass for it")
	assert.Equal(t, "khan", cs[3].User.Login, "a roster login that is its own name stays")
	tl, _ := f.Timeline(context.Background(), "o", "r", 1)
	assert.Equal(t, "guppi", tl[0].User.Login)
	p, _ := f.PullRequest(context.Background(), "o", "r", 1)
	assert.Equal(t, "bob", p.User.Login)
	assert.Equal(t, "garfield", p.RequestedReviewers[0].Login)

	assert.Equal(t, stub{}, Unwrap(f))
	assert.Equal(t, f.(*aliased).Forge, Unwrap(WithAccounts(f, map[string]string{"x[bot]": "x"})), "never wrapped twice")
	assert.Equal(t, stub{}, WithAccounts(stub{}, map[string]string{"bob": "bob"}), "Forgejo's logins are the names")
}
