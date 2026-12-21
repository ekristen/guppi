package setupgh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/github"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// Options is one run of setup github.
type Options struct {
	Root      string // the configuration
	Portfolio string
	Dist      string   // a build of Root: each persona's compiled roles
	Prefix    string   // put before each new App's name: <prefix><who>-<owner><suffix>
	Suffix    string   // appended to each new App's name
	Only      []string // just these personas (or the dispatcher's name)
	DryRun    bool
	Port      int // the local server's; 0 picks one
	Out       io.Writer
	Open      func(url string) // opens a page in the operator's browser
	Client    *Client
	// Event, when set, hears each App's progress, for a page to show it.
	Event func(Event)
	// InstallWait is how long to wait for an App's installation (15m), Poll how
	// often to look (3s).
	InstallWait, Poll time.Duration
}

// Event is one App's progress: Who (the persona or the dispatcher), App (its
// name), State (todo: to create; have: made, its installation to check; skip;
// creating; made; installing; installed; failed) and Detail.
type Event struct {
	Who, App, State, Detail string
	Perms                   string `json:",omitempty"`
}

func (o Options) emit(e Event) {
	if o.Event != nil {
		o.Event(e)
	}
}

// Target is an App the portfolio needs: a persona holding a stage, or the
// dispatcher.
type Target struct {
	Who        string
	Dispatcher bool
	Account    string // its login, as the configuration has it
	App        string // its App's client ID, when it has one
	Perms      Perms
	Roles      []string
	Name       string // the App's name, for one to create
	Key        string // its key's path, for one that has an App
	Action     string // create, install (checks, and installs if missing), or skip
	Why        string // for a skip
}

// Plan is the portfolio and what setup github would do for each of its Apps.
func Plan(o Options) (*portfolio.Portfolio, []Target, error) {
	p, err := portfolio.Load(o.Root, o.Portfolio)
	if err != nil {
		return nil, nil, err
	}
	if p.Kind != "github" {
		return nil, nil, fmt.Errorf("portfolio %s is on %s, not GitHub: setup github makes GitHub Apps", p.Name, p.Kind)
	}
	var who []string
	for _, st := range p.Stages {
		if !contains(who, st.Persona) {
			who = append(who, st.Persona)
		}
	}
	sort.Strings(who)
	who = append(who, p.Dispatcher)
	var out []Target
	for _, w := range who {
		if len(o.Only) > 0 && !contains(o.Only, w) {
			continue
		}
		t := Target{Who: w, Dispatcher: w == p.Dispatcher, App: p.Apps[w]}
		if t.Dispatcher {
			t.Account, t.Perms, t.Roles = p.DispatcherAccount, DispatcherPerms, []string{"dispatcher"}
		} else {
			t.Account = p.Accounts[w]
			if t.Perms, t.Roles, err = PersonaPerms(o.Dist, w, p.Name); err != nil {
				return nil, nil, err
			}
		}
		switch {
		case t.App == "":
			t.Action, t.Name = "create", AppName(o.Prefix, w, p.Owner, o.Suffix)
			if err := checkAppName(t.Name); err != nil {
				return nil, nil, fmt.Errorf("%s's App: %w", w, err)
			}
		case t.Account == "":
			t.Action, t.Why = "skip", "it has an App but no account (its [bot] login) to find the key by"
		default:
			t.Key = filepath.Join(o.Root, ".keys", strings.TrimSuffix(t.Account, "[bot]")+".app.pem")
			if _, err := os.Stat(t.Key); err != nil {
				t.Action, t.Why = "skip", "it has an App but no key "+t.Key+": not one setup github made (doctor reports it)"
			} else {
				t.Action = "install"
			}
		}
		out = append(out, t)
	}
	for _, w := range o.Only {
		if !contains(who, w) {
			return nil, nil, fmt.Errorf("--only %s: not a persona holding a stage in %s, nor its dispatcher", w, p.Name)
		}
	}
	return p, out, nil
}

// AppName is the name of WHO's App on OWNER: <prefix><who>-<owner><suffix>.
func AppName(prefix, who, owner, suffix string) string { return prefix + who + "-" + owner + suffix }

// maxAppName is the longest name GitHub takes for an App.
const maxAppName = 34

var reAppName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*[A-Za-z0-9]$`)

// checkAppName is what GitHub would refuse in an App's name, which is also its
// slug and its bot's login: up to 34 letters, digits and dashes.
func checkAppName(n string) error {
	switch {
	case len(n) > maxAppName:
		return fmt.Errorf("%q is %d characters; GitHub takes at most %d (a shorter --prefix or --suffix)", n, len(n),
			maxAppName)
	case !reAppName.MatchString(n):
		return fmt.Errorf("%q: letters, digits and dashes, not starting or ending with a dash", n)
	}
	return nil
}

func contains(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

// Run does what Plan says: creates each missing App, writes its key and
// identity at once, and sees each App installed on the owner. It returns whether
// it changed the configuration.
func Run(ctx context.Context, o Options) (bool, error) {
	if o.InstallWait == 0 {
		o.InstallWait = 15 * time.Minute
	}
	if o.Poll == 0 {
		o.Poll = 3 * time.Second
	}
	p, ts, err := Plan(o)
	if err != nil {
		return false, err
	}
	w := o.Out
	for _, t := range ts {
		fmt.Fprintf(w, "%-12s %-8s %s\n", t.Who, t.Action, describe(t))
		e := Event{Who: t.Who, App: t.Name, State: "todo", Perms: t.Perms.String()}
		switch t.Action {
		case "install":
			e.App, e.State = strings.TrimSuffix(t.Account, "[bot]"), "have"
		case "skip":
			e.App, e.State, e.Detail = strings.TrimSuffix(t.Account, "[bot]"), "skip", t.Why
		}
		o.emit(e)
	}
	if o.DryRun {
		return false, dryRun(w, p, ts, o)
	}
	org, err := o.Client.IsOrg(ctx, p.Owner)
	if err != nil {
		return false, fmt.Errorf("owner %s: %w", p.Owner, err)
	}
	target := o.Client.Web + "/settings/apps/new"
	if org {
		target = o.Client.Web + "/organizations/" + p.Owner + "/settings/apps/new"
	}
	var srv *Server
	changed := false
	for _, t := range ts {
		switch t.Action {
		case "skip":
			continue
		case "create":
			if srv == nil {
				if srv, err = Listen(o.Port); err != nil {
					return changed, err
				}
				defer func() { _ = srv.Close() }()
				if !org {
					fmt.Fprintf(w, "\n%s is a user: be signed in to GitHub as %s in the browser, since a private App "+
						"installs only on the account that owns it.\n", p.Owner, p.Owner)
				}
			}
			o.emit(Event{Who: t.Who, App: t.Name, State: "creating"})
			app, err := create(ctx, o, p, t, srv, target)
			if err != nil {
				o.emit(Event{Who: t.Who, App: t.Name, State: "failed", Detail: err.Error()})
				return changed, fmt.Errorf("%s: %w", t.Who, err)
			}
			o.emit(Event{Who: t.Who, App: app.Slug, State: "made", Detail: "client ID " + app.ClientID})
			changed = true
			t.Key, t.App, t.Account = app.key, app.ClientID, app.Slug+"[bot]"
			if err := install(ctx, o, p, t, app.Slug); err != nil {
				o.emit(Event{Who: t.Who, App: app.Slug, State: "failed", Detail: err.Error()})
				return changed, fmt.Errorf("%s: %w", t.Who, err)
			}
		case "install":
			slug := strings.TrimSuffix(t.Account, "[bot]")
			if err := install(ctx, o, p, t, slug); err != nil {
				o.emit(Event{Who: t.Who, App: slug, State: "failed", Detail: err.Error()})
				return changed, fmt.Errorf("%s: %w", t.Who, err)
			}
		}
	}
	return changed, nil
}

func describe(t Target) string {
	switch t.Action {
	case "create":
		return fmt.Sprintf("App %s for %s: %s", t.Name, strings.Join(t.Roles, ", "), t.Perms)
	case "install":
		return fmt.Sprintf("App %s (%s): see it installed", t.Account, t.App)
	}
	return t.Why
}

func dryRun(w io.Writer, p *portfolio.Portfolio, ts []Target, o Options) error {
	fmt.Fprintf(w, "\nWithout --dry-run, after the Apps: compile, the inbox %s/%s (gh), secrets --fix, labels "+
		"--apply, a commit, doctor.\n", p.Owner, p.Inbox)
	for _, t := range ts {
		if t.Action != "create" {
			continue
		}
		m := NewManifest(t.Name, "https://github.com/"+p.Owner, description(t, p), t.Perms)
		m.RedirectURL = "http://127.0.0.1:<port>/callback"
		var data strings.Builder
		enc := json.NewEncoder(&data)
		enc.SetEscapeHTML(false)
		enc.SetIndent("  ", "  ")
		if err := enc.Encode(m); err != nil {
			return err
		}
		fmt.Fprintf(w, "\n%s's manifest:\n  %s", t.Who, data.String())
		slug := t.Name
		if t.Dispatcher {
			fmt.Fprintf(w, "would write: .keys/%s.app.pem; portfolios/%s.yaml dispatcher_account and dispatcher_app\n",
				slug, p.Name)
		} else {
			fmt.Fprintf(w, "would write: .keys/%s.app.pem; personas/%s/persona.yaml identity.github account, app, "+
				"git_author\n", slug, t.Who)
		}
	}
	return nil
}

func description(t Target, p *portfolio.Portfolio) string {
	if t.Dispatcher {
		return fmt.Sprintf("guppi's dispatcher for %s: labels, comments, records and merges.", p.Owner)
	}
	return fmt.Sprintf("guppi persona %s for %s (%s).", t.Who, p.Owner, strings.Join(t.Roles, ", "))
}

type made struct {
	*Created
	key string
}

// create makes T's App: the manifest flow, the conversion, the key, the bot's
// email, and the identity written down before anything else happens.
func create(ctx context.Context, o Options, p *portfolio.Portfolio, t Target, srv *Server, target string) (*made, error) {
	w := o.Out
	m := NewManifest(t.Name, "https://github.com/"+p.Owner, description(t, p), t.Perms)
	fmt.Fprintf(w, "\n%s: opening %s/ , which sends the manifest for %s to GitHub. Check the name, then click "+
		"Create.\n", t.Who, srv.Base(), t.Name)
	code, err := srv.Create(ctx, m, target, o.Open)
	if err != nil {
		return nil, err
	}
	app, err := o.Client.Convert(ctx, code)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(app.Owner.Login, p.Owner) {
		return nil, fmt.Errorf("GitHub made App %s under %s, not %s: a private App installs only on its owner. Delete it "+
			"(https://github.com/settings/apps/%s/advanced), sign in as %s, and run setup github again",
			app.Slug, app.Owner.Login, p.Owner, app.Slug, p.Owner)
	}
	key, err := WriteKey(o.Root, app.Slug, app.PEM)
	if err != nil {
		return nil, fmt.Errorf("App %s made, but its key: %w (its key is lost: delete the App and run again)", app.Slug, err)
	}
	id := Identity{Login: app.Slug + "[bot]", ClientID: app.ClientID, AppID: app.ID, Name: app.Name}
	if bot, err := o.Client.BotID(ctx, app.Slug); err == nil && bot > 0 {
		id.Email = fmt.Sprintf("%d+%s[bot]@users.noreply.github.com", bot, app.Slug)
	} else {
		fmt.Fprintf(w, "  its bot user isn't found yet (%v): git_author left for you\n", err)
	}
	if t.Dispatcher {
		err = WriteDispatcher(o.Root, p.Name, id)
	} else {
		err = WritePersona(o.Root, t.Who, id)
	}
	if err != nil {
		return nil, fmt.Errorf("App %s made and its key in %s, but the configuration: %w; write identity %s, app %s "+
			"yourself", app.Slug, key, err, id.Login, id.ClientID)
	}
	fmt.Fprintf(w, "  made App %s (id %d, client ID %s): key %s, identity written\n", app.Name, app.ID, app.ClientID, key)
	return &made{Created: app, key: key}, nil
}

// install sees T's App installed on the owner: if it isn't, it opens the install
// page and waits for the installation.
func install(ctx context.Context, o Options, p *portfolio.Portfolio, t Target, slug string) error {
	check := func() (bool, error) {
		jwt, err := github.AppJWT(t.Key, t.App)
		if err != nil {
			return false, err
		}
		return o.Client.Installed(ctx, jwt, p.Owner)
	}
	ok, err := check()
	if err != nil {
		return err
	}
	if ok {
		fmt.Fprintf(o.Out, "  %s is installed on %s\n", slug, p.Owner)
		o.emit(Event{Who: t.Who, App: slug, State: "installed"})
		return nil
	}
	o.emit(Event{Who: t.Who, App: slug, State: "installing"})
	page := o.Client.Web + "/apps/" + slug + "/installations/new"
	fmt.Fprintf(o.Out, "  install %s on %s: pick the repositories guppi works (and the inbox, %s), then Install. "+
		"Waiting…\n", slug, p.Owner, p.Inbox)
	o.Open(page)
	deadline := time.Now().Add(o.InstallWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(o.Poll):
		}
		if ok, err = check(); err != nil {
			return err
		}
		if ok {
			fmt.Fprintf(o.Out, "  %s is installed on %s\n", slug, p.Owner)
			o.emit(Event{Who: t.Who, App: slug, State: "installed"})
			return nil
		}
	}
	return errors.New("not installed within " + o.InstallWait.String() + ": install it at " + page +
		" and run setup github again (it picks up where it stopped)")
}
