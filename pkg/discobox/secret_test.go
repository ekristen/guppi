package discobox

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stdinRunner struct {
	args  []string
	stdin string
	out   string
}

func (r *stdinRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	r.args = args
	return []byte(r.out), nil
}

func (r *stdinRunner) RunStdin(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
	r.args, r.stdin = args, string(stdin)
	return nil, nil
}

// The token goes on standard input: never in the arguments, which ps shows.
func TestSetToken(t *testing.T) {
	r := &stdinRunner{}
	c := &Client{R: r}
	exp := time.UnixMilli(1765800000000)
	require.NoError(t, c.SetToken(context.Background(), "khan-github", "ghs_secret", exp))
	assert.Equal(t, []string{"secret", "update", "khan-github", "--value-json", "@/dev/stdin"}, r.args)
	assert.NotContains(t, strings.Join(r.args, " "), "ghs_secret")
	assert.JSONEq(t, `{"token":"ghs_secret","accessTokenExpiresAt":1765800000000}`, r.stdin)
}

func TestSecretNames(t *testing.T) {
	r := &stdinRunner{out: `{"secrets":[{"name":"bob1","type":"token"},{"name":"khan-github"}]}`}
	names, err := (&Client{R: r}).SecretNames(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"bob1", "khan-github"}, names)
	assert.Equal(t, []string{"secret", "ls", "-o", "json"}, r.args)
}

func TestSecrets(t *testing.T) {
	r := &stdinRunner{out: `{"secrets":[{"name":"khan-github","type":"token","ttlSeconds":3000,
		"refreshCommand":["/bin/guppi","--portfolio","oss","token","khan"],
		"routes":[{"hosts":["api.github.com"]},{"hosts":["github.com"],"paths":["/alice/**"]},
		{"methods":["PUT"],"hosts":["api.github.com"],"paths":["/repos/*/*/pulls/*/merge"],"blocked":true},
		{"hosts":["api.github.com"],"graphql":{"ops":["query"]}}]}]}`}
	l, err := (&Client{R: r}).Secrets(context.Background())
	require.NoError(t, err)
	require.Len(t, l, 1)
	assert.Equal(t, []string{"/bin/guppi", "--portfolio", "oss", "token", "khan"}, l[0].RefreshCommand)
	assert.Equal(t, 3000, l[0].TTLSeconds)
	var routes []string
	for _, rt := range l[0].Routes {
		routes = append(routes, rt.String())
	}
	assert.Equal(t, []string{"api.github.com", "github.com/alice/**",
		"PUT api.github.com/repos/*/*/pulls/*/merge=blocked", "api.github.com (+options)"}, routes)
}

func TestRefreshSecret(t *testing.T) {
	r := &stdinRunner{}
	c := &Client{R: r}
	s := RefreshSecret{Name: "bill-github", Routes: []string{"api.github.com", "github.com/alice/**"},
		Refresh: "/bin/guppi --portfolio oss token bill", TTL: "50m"}
	require.NoError(t, c.CreateRefreshSecret(context.Background(), s))
	assert.Equal(t, []string{"secret", "create", "--name", "bill-github", "--type", "token",
		"--route", "api.github.com", "--route", "github.com/alice/**",
		"--refresh-command", "/bin/guppi --portfolio oss token bill", "--ttl", "50m"}, r.args)
	require.NoError(t, c.UpdateRefreshSecret(context.Background(), s))
	assert.Equal(t, []string{"secret", "update", "bill-github",
		"--route", "api.github.com", "--route", "github.com/alice/**",
		"--refresh-command", "/bin/guppi --portfolio oss token bill", "--ttl", "50m"}, r.args)
}
