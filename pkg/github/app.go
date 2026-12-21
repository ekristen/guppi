package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	gh "github.com/google/go-github/v93/github"

	"github.com/ekristen/guppi/pkg/config"
)

// App is a GitHub App an account calls as: the JWT's issuer (the App's client ID,
// or its App ID) and the path of its private key (PEM, PKCS#1 or PKCS#8 RSA).
type App struct {
	Issuer string
	Key    string
	// ReadContents caps the contents permission of the account's everyday token at
	// read, whatever the App may: the dispatcher writes code only through a token
	// it mints for one merge (Scoped) and revokes.
	ReadContents bool
}

// AppKey is the private key of the App whose bot is LOGIN: .keys/<slug>.app.pem,
// the slug being the login without its [bot].
func AppKey(login string) string {
	return config.KeyPath(strings.TrimSuffix(login, "[bot]") + ".app.pem")
}

// renewBefore is how long before it expires a minted token is replaced.
const renewBefore = 5 * time.Minute

// Minter is each account's token: an App's installation token for the owner
// called on, minted from the App's key and kept until renewBefore its expiry;
// an account with no App, its .keys/github-<who>-token. Neither the key nor a
// token is ever logged or put in an error.
type Minter struct {
	API  string // the GitHub API base URL
	HTTP *http.Client
	Apps map[string]App // who -> the App it calls as
	Now  func() time.Time

	mu       sync.Mutex
	tokens   map[[2]string]minted  // {who, owner}
	installs map[[2]string]install // {who, owner} -> the installation
}

// install is an App's installation on an owner: its ID, and what it may grant.
type install struct {
	id    int64
	perms *gh.InstallationPermissions
}

type minted struct {
	token   string
	expires time.Time
	perms   map[string]string // what the installation granted: contents=read, issues=write, ...
}

// Permissions is what WHO's installation on OWNER granted its last token, as
// "name=level", sorted; nil before a token was minted.
func (m *Minter) Permissions(who, owner string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[[2]string{who, owner}]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(t.perms))
	for k, v := range t.perms {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// Grants is what WHO's installation on OWNER may grant, name -> level: more than
// the everyday token, for an App with ReadContents. Empty before a token was minted.
func (m *Minter) Grants(who, owner string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	in, ok := m.installs[[2]string{who, owner}]
	if !ok || in.perms == nil {
		return out
	}
	b, _ := json.Marshal(in.perms)
	_ = json.Unmarshal(b, &out)
	return out
}

// Use sets the API and the Apps, as a reloaded configuration has them: a token
// or installation of an account whose App (or API) changed is forgotten.
func (m *Minter) Use(api string, apps map[string]App) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.tokens {
		if api != m.API || apps[k[0]] != m.Apps[k[0]] {
			delete(m.tokens, k)
		}
	}
	for k := range m.installs {
		if api != m.API || apps[k[0]] != m.Apps[k[0]] {
			delete(m.installs, k)
		}
	}
	m.API, m.Apps = api, apps
}

func (m *Minter) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Token is WHO's token for calls on OWNER's repositories.
func (m *Minter) Token(ctx context.Context, who, owner string) (string, error) {
	m.mu.Lock()
	_, ok := m.Apps[who]
	m.mu.Unlock()
	if !ok {
		return fileToken(who)
	}
	tok, _, err := m.Fresh(ctx, who, owner, false)
	return tok, err
}

// Fresh is WHO's installation token on OWNER and when it expires: the kept one,
// or with mint, always a new one (for a box's secret, which then has the hour).
// WHO must have an App.
func (m *Minter) Fresh(ctx context.Context, who, owner string, mint bool) (string, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	app, ok := m.Apps[who]
	if !ok {
		return "", time.Time{}, fmt.Errorf("%s has no GitHub App", who)
	}
	k := [2]string{who, owner}
	if t, ok := m.tokens[k]; ok && !mint && m.now().Add(renewBefore).Before(t.expires) {
		return t.token, t.expires, nil
	}
	t, err := m.mint(ctx, app, k)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%s's App token for %s: %w", who, owner, err)
	}
	if m.tokens == nil {
		m.tokens = map[[2]string]minted{}
	}
	m.tokens[k] = t
	return t.token, t.expires, nil
}

// Reaches says whether WHO's App is installed on OWNER/REPO: an installation on
// the owner may name only some repositories, and a token minted from it is refused
// on the others. One call, as the App.
func (m *Minter) Reaches(ctx context.Context, who, owner, repo string) error {
	m.mu.Lock()
	app, ok := m.Apps[who]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s has no GitHub App", who)
	}
	cl, err := m.appClient(app)
	if err != nil {
		return err
	}
	if _, _, err := cl.Apps.GetRepositoryInstallation(ctx, owner, repo); err != nil {
		var er *gh.ErrorResponse
		if errors.As(err, &er) && er.Response != nil && er.Response.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%s's App is not installed on %s/%s: add the repository to its installation", who, owner, repo)
		}
		return fmt.Errorf("%s's App on %s/%s: %w", who, owner, repo, conv(err))
	}
	return nil
}

// appClient is a client that calls as the App itself, with a JWT signed by its key.
func (m *Minter) appClient(app App) (*gh.Client, error) {
	key, err := loadKey(app.Key)
	if err != nil {
		return nil, err
	}
	jwt, err := signJWT(key, app.Issuer, m.now())
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(m.API, "/") + "/"
	return gh.NewClient(gh.WithHTTPClient(m.httpClient()), gh.WithAuthToken(jwt), gh.WithURLs(&base, &base),
		gh.WithUserAgent("guppi"))
}

// mint signs a JWT with APP's key, finds its installation on the owner (once),
// and has GitHub mint an installation token. Called with mu held.
func (m *Minter) mint(ctx context.Context, app App, k [2]string) (minted, error) {
	cl, err := m.appClient(app)
	if err != nil {
		return minted{}, err
	}
	in, err := m.install(ctx, cl, k)
	if err != nil {
		return minted{}, err
	}
	var opts *gh.InstallationTokenOptions
	if app.ReadContents && in.perms != nil && in.perms.GetContents() == "write" {
		// Ask for everything the installation grants, contents at read: a token
		// may only ever be narrower than its request.
		p := *in.perms
		p.Contents = gh.Ptr("read")
		opts = &gh.InstallationTokenOptions{Permissions: &p}
	}
	tok, _, err := cl.Apps.CreateInstallationToken(ctx, in.id, opts)
	if err != nil {
		var er *gh.ErrorResponse
		if errors.As(err, &er) && er.Response != nil && er.Response.StatusCode == http.StatusNotFound {
			delete(m.installs, k) // uninstalled since: find it again next time
		}
		return minted{}, conv(err)
	}
	if tok.GetToken() == "" {
		return minted{}, errors.New("GitHub answered with no token")
	}
	perms := map[string]string{}
	if p := tok.GetPermissions(); p != nil {
		b, _ := json.Marshal(p)
		_ = json.Unmarshal(b, &perms)
	}
	return minted{token: tok.GetToken(), expires: tok.GetExpiresAt().Time, perms: perms}, nil
}

// install is the App's installation on k's owner, found once. Called with mu held.
func (m *Minter) install(ctx context.Context, cl *gh.Client, k [2]string) (install, error) {
	if in, ok := m.installs[k]; ok {
		return in, nil
	}
	in, err := installation(ctx, cl, k[1])
	if err != nil {
		return install{}, err
	}
	if m.installs == nil {
		m.installs = map[[2]string]install{}
	}
	m.installs[k] = in
	return in, nil
}

// Scoped mints a token of WHO's App for one repository with only PERMS (name ->
// level, e.g. contents=write), kept nowhere: the caller revokes it (Revoke) when
// done. GitHub refuses it if the installation doesn't grant PERMS or reach REPO.
func (m *Minter) Scoped(ctx context.Context, who, owner, repo string, perms map[string]string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	app, ok := m.Apps[who]
	if !ok {
		return "", fmt.Errorf("%s has no GitHub App", who)
	}
	cl, err := m.appClient(app)
	if err != nil {
		return "", err
	}
	in, err := m.install(ctx, cl, [2]string{who, owner})
	if err != nil {
		return "", fmt.Errorf("%s's App token for %s/%s: %w", who, owner, repo, err)
	}
	var p gh.InstallationPermissions
	b, _ := json.Marshal(perms)
	if err := json.Unmarshal(b, &p); err != nil {
		return "", err
	}
	tok, _, err := cl.Apps.CreateInstallationToken(ctx, in.id,
		&gh.InstallationTokenOptions{Repositories: []string{repo}, Permissions: &p})
	if err != nil {
		return "", fmt.Errorf("%s's App token for %s/%s: %w", who, owner, repo, conv(err))
	}
	if tok.GetToken() == "" {
		return "", errors.New("GitHub answered with no token")
	}
	return tok.GetToken(), nil
}

// Revoke ends TOKEN (an installation token) at GitHub: calls with it are 401 after.
func (m *Minter) Revoke(ctx context.Context, token string) error {
	base := strings.TrimRight(m.API, "/") + "/"
	cl, err := gh.NewClient(gh.WithHTTPClient(m.httpClient()), gh.WithAuthToken(token), gh.WithURLs(&base, &base),
		gh.WithUserAgent("guppi"))
	if err != nil {
		return err
	}
	if _, err := cl.Apps.RevokeInstallationToken(ctx); err != nil {
		return conv(err)
	}
	return nil
}

func (m *Minter) httpClient() *http.Client {
	if m.HTTP != nil {
		return m.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// installation is the App's installation on OWNER, a user's or an organization's.
func installation(ctx context.Context, cl *gh.Client, owner string) (install, error) {
	inst, _, err := cl.Apps.GetUserInstallation(ctx, owner)
	if err != nil {
		var err2 error
		if inst, _, err2 = cl.Apps.GetOrganizationInstallation(ctx, owner); err2 != nil {
			return install{}, fmt.Errorf("the App is not installed on %s: %w", owner, conv(err))
		}
	}
	return install{id: inst.GetID(), perms: inst.Permissions}, nil
}

// loadKey reads an App's RSA private key. A key others can read is refused.
func loadKey(path string) (*rsa.PrivateKey, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is readable by group or others (chmod 600 it)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("%s: no PEM block", path)
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: not an RSA private key", path)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an RSA private key", path)
	}
	return rk, nil
}

// signJWT is the App's JWT: RS256, iss the issuer, iat backdated 60s for clock
// drift, exp 9 minutes out (GitHub allows 10).
func signJWT(key *rsa.PrivateKey, issuer string, now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": issuer,
	})
	if err != nil {
		return "", err
	}
	signing := header + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

// AppJWT is the JWT of the App whose key is KEY and whose issuer is ISSUER (its
// client ID or App ID), for calls as the App itself, such as listing its
// installations.
func AppJWT(key, issuer string) (string, error) {
	k, err := loadKey(key)
	if err != nil {
		return "", err
	}
	return signJWT(k, issuer, time.Now())
}
