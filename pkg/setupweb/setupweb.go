// Package setupweb is `guppi config init --web`: a step-by-step setup page. The
// answers are written by the same writer as the flags (pkg/starter); then, on
// GitHub, the page walks the operator through setup github, App by App. It serves
// on loopback only, behind a one-time token in its URL, and stops when the
// operator says done.
package setupweb

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ekristen/guppi/pkg/setupgh"
	"github.com/ekristen/guppi/pkg/starter"
)

//go:embed page.html
var pageFS embed.FS

var page = template.Must(template.ParseFS(pageFS, "page.html"))

// Run is one setup github run the page starts.
type Run struct {
	Out       io.Writer
	Portfolio string
	Dry       bool
	Port      int
	// Prefix and Suffix go around each new App's name, <prefix><who>-<owner><suffix>.
	Prefix, Suffix string
	Open           func(string)
	Event          func(setupgh.Event)
}

// Config is what the page needs from guppi.
type Config struct {
	Root string
	Port int // 0 picks one
	// AppsPort is the port setup github's own page (the manifest form and GitHub's
	// redirect back) listens on, which GitHub sends the browser to on 127.0.0.1;
	// fixed, so a port forward can carry it. 0 picks one.
	AppsPort  int
	Gitignore string // for a new configuration
	// Build compiles and installs the configuration, printing its report; false
	// when it has errors.
	Build func(w io.Writer) (bool, error)
	// SetupGitHub runs setup github.
	SetupGitHub func(ctx context.Context, r Run) error
	// Discobox says whether discobox answers, for the secrets step (nil: don't check).
	Discobox func(ctx context.Context) error
	Open     func(string) // opens the page in the operator's browser
	Out      io.Writer    // the terminal
}

// server is one setup page's state.
type server struct {
	cfg   Config
	token string
	base  string
	done  chan struct{}
	once  sync.Once

	mu       sync.Mutex
	written  []string
	s        starter.Starter // as written, normalized
	report   string          // the build's
	built    bool
	log      *logBuf
	running  bool
	ran      bool
	dry      bool
	link     string // the page setup github waits on the operator to open
	runErr   string
	progress []setupgh.Event // each App's latest, in the order first heard
	answers  url.Values      // the last answers written, to change them
	madeGit  bool            // the commit made the git repository
	appsMade bool            // an App was made: the written files are no longer the page's to take back
}

// Serve runs the page until the operator is done or CTX ends.
func Serve(ctx context.Context, cfg Config) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	if err != nil {
		return err
	}
	tok := make([]byte, 24)
	if _, err := rand.Read(tok); err != nil {
		return err
	}
	s := &server{cfg: cfg, token: base64.RawURLEncoding.EncodeToString(tok), base: "http://" + ln.Addr().String(),
		done: make(chan struct{}), log: &logBuf{out: cfg.Out}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/write", s.write)
	mux.HandleFunc("/unwrite", s.unwrite)
	mux.HandleFunc("/discobox", s.discobox)
	mux.HandleFunc("/apps", s.apps)
	mux.HandleFunc("/status", s.status)
	mux.HandleFunc("/done", s.finish)
	srv := &http.Server{Handler: s.guard(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	u := s.base + "/?t=" + url.QueryEscape(s.token)
	fmt.Fprintf(cfg.Out, "The setup page is at %s (this machine only; the link is the key). Ctrl-C stops it.\n", u)
	if cfg.AppsPort != 0 {
		fmt.Fprintf(cfg.Out, "Through a port forward, forward %d too: GitHub sends the browser back to "+
			"127.0.0.1:%d after each Create, on the same port.\n", cfg.AppsPort, cfg.AppsPort)
	}
	cfg.Open(u)
	select {
	case <-ctx.Done():
	case <-s.done:
	}
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// loopback is whether HOST (a request's Host, with or without a port) names this
// machine: localhost, 127.0.0.0/8 or ::1, on any port, so the page works through
// a port forward (ssh -L, a terminal's forward) that maps another local port.
func loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// guard admits only requests carrying the token, addressed to a loopback name:
// a site that points its own name at 127.0.0.1 (DNS rebinding) is refused.
func (s *server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "this page answers only on localhost or 127.0.0.1 (Host was "+r.Host+")", http.StatusForbidden)
			return
		}
		t := r.URL.Query().Get("t")
		if r.Method == http.MethodPost {
			t = r.PostFormValue("t")
		}
		if subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) != 1 {
			http.Error(w, "this page needs the link guppi printed", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// castView is a cast as the page shows it.
type castView struct {
	ID, Title, Blurb string
	Members          []starter.Member
}

// written is what the page shows once the configuration is written.
type written struct {
	Portfolio, Forge, Owner, Operator, Inbox string
	GitHub, Built                            bool
	Files                                    []string
	Report                                   string
	Personas                                 []string
	Who                                      map[string]string
	Roles                                    map[string]string
}

// view is what the template renders: the page's data, as JSON for its script.
type view struct {
	Token, Root string
	Data        template.JS
}

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	var casts []castView
	for _, c := range starter.Casts {
		casts = append(casts, castView{c.ID, c.Title, c.Blurb, c.Members})
	}
	s.mu.Lock()
	data := map[string]any{"casts": casts, "root": s.cfg.Root, "protected": starter.DefaultProtected,
		"ignore": starter.DefaultIgnore}
	if s.answers != nil {
		a := map[string]string{}
		for k := range s.answers {
			if k != "t" {
				a[k] = s.answers.Get(k)
			}
		}
		data["answers"] = a
	}
	if s.written != nil {
		data["written"] = written{Portfolio: s.s.Portfolio, Forge: s.s.Forge, Owner: s.s.Owner, Operator: s.s.Operator,
			Inbox: s.s.Inbox, GitHub: s.s.GitHub(), Built: s.built, Files: s.written, Report: s.report,
			Personas: s.s.Personas(), Who: s.s.Who(), Roles: s.s.Roles()}
	}
	s.mu.Unlock()
	js, err := json.Marshal(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var b bytes.Buffer
	if err := page.Execute(&b, view{Token: s.token, Root: s.cfg.Root, Data: template.JS(js)}); err != nil { //nolint:gosec // json.Marshal escapes <, > and &
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b.Bytes())
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// write takes the answers, writes the starter, builds it and commits it. It
// answers {errors: [...]} for answers the starter refuses, else {ok: true}.
func (s *server) write(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.written != nil {
		reply(w, map[string]any{"ok": true})
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	st := starter.Starter{Portfolio: f("portfolio"), Owner: f("owner"), Operator: f("operator"), Name: f("name"),
		Inbox: f("inbox"), Voice: r.PostFormValue("voice"), Cast: f("cast"), Forge: "github", Kind: f("kind"),
		Approvers: splitList(f("approvers")), Reviewers: splitList(f("reviewers")),
		Policy: starter.Policy{Preset: f("policy"), Intake: f("intake"), IntakeSince: f("intake_since"),
			Community: f("community"), CommunitySince: f("community_since"),
			MergeMethod: f("merge_method"), TrustedAuthors: splitList(f("trusted_authors"))}}
	for k, p := range map[string]*int{"intake_per_day": &st.Policy.IntakePerDay, "max_in_flight": &st.Policy.MaxInFlight} {
		if v := f(k); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				reply(w, map[string]any{"errors": []string{fmt.Sprintf("%s %q: a number", strings.ReplaceAll(k, "_", " "), v)}})
				return
			}
			*p = n
		}
	}
	if _, ok := r.PostForm["community_ignore"]; ok {
		st.Policy.CommunityIgnore = append([]string{}, splitList(f("community_ignore"))...)
	}
	if _, ok := r.PostForm["protected"]; ok {
		st.Policy.Protected = []string{}
		for _, l := range strings.Split(r.PostFormValue("protected"), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				st.Policy.Protected = append(st.Policy.Protected, l)
			}
		}
	}
	if f("forge") == "forgejo" {
		st.Forge = f("forge_host")
		if st.Forge == "" {
			reply(w, map[string]any{"errors": []string{"forge: the Forgejo's host name (forge.example.com)"}})
			return
		}
	}
	if st.Cast == "custom" {
		st.Names = map[string]string{}
		for _, role := range []string{"pm", "researcher", "qa", "developer", "reviewer"} {
			st.Names[role] = f("name_" + role)
		}
	}
	files, err := starter.Write(s.cfg.Root, st, s.cfg.Gitignore)
	if err != nil {
		reply(w, map[string]any{"errors": strings.Split(err.Error(), "; ")})
		return
	}
	_ = st.Normalize()
	s.s, s.written = st, files
	fmt.Fprintf(s.cfg.Out, "wrote %d files into %s\n", len(files), s.cfg.Root)
	var rep bytes.Buffer
	ok, err := s.cfg.Build(&rep)
	if err != nil {
		fmt.Fprintf(&rep, "build: %v\n", err)
	}
	s.built = ok && err == nil
	if f("commit") != "off" {
		_, err := os.Stat(filepath.Join(s.cfg.Root, ".git"))
		s.madeGit = errors.Is(err, fs.ErrNotExist)
		setupgh.Commit(r.Context(), &rep, s.cfg.Root, "guppi starter: "+st.Portfolio, ".")
	}
	s.answers = r.PostForm
	s.report = rep.String()
	reply(w, map[string]any{"ok": true})
}

// unwrite takes back what write wrote, to change the answers: its files (the
// directories they emptied) and the git repository its commit made. Once an App
// was made from them it refuses: the App's key and identity are in them.
func (s *server) unwrite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.written == nil:
		reply(w, map[string]any{"ok": true})
		return
	case s.running:
		reply(w, map[string]any{"errors": []string{"setup github is running; wait for it to stop"}})
		return
	case s.appsMade:
		reply(w, map[string]any{"errors": []string{"an App was made from these answers, and its key and identity " +
			"are in the files: change them in the configuration instead (guppi config check after)"}})
		return
	}
	dirs := map[string]bool{}
	for _, p := range s.written {
		full := filepath.Join(s.cfg.Root, filepath.FromSlash(p))
		if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
			reply(w, map[string]any{"errors": []string{err.Error()}})
			return
		}
		for d := filepath.Dir(full); d != s.cfg.Root && strings.HasPrefix(d, s.cfg.Root); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	dirs[filepath.Join(s.cfg.Root, ".keys")] = true
	var ds []string
	for d := range dirs {
		ds = append(ds, d)
	}
	sort.Slice(ds, func(i, j int) bool { return len(ds[i]) > len(ds[j]) }) // deepest first
	for _, d := range ds {
		_ = os.Remove(d) // only if empty
	}
	if s.madeGit {
		_ = os.RemoveAll(filepath.Join(s.cfg.Root, ".git"))
	}
	fmt.Fprintf(s.cfg.Out, "took back %d files from %s, to change the answers\n", len(s.written), s.cfg.Root)
	s.written, s.built, s.report, s.madeGit = nil, false, "", false
	s.ran, s.dry, s.runErr, s.progress = false, false, "", nil
	reply(w, map[string]any{"ok": true})
}

// discobox reports whether discobox answers: setup github's secrets step needs it.
func (s *server) discobox(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Discobox == nil {
		reply(w, map[string]any{"ok": true, "unchecked": true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.cfg.Discobox(ctx); err != nil {
		reply(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	reply(w, map[string]any{"ok": true})
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		out = append(out, strings.TrimPrefix(p, "@"))
	}
	return out
}

// apps starts setup github (or its dry run) in the background; the page follows
// it by /status.
func (s *server) apps(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	if s.written == nil || !s.built || !s.s.GitHub() || s.running {
		s.mu.Unlock()
		reply(w, map[string]any{"ok": false})
		return
	}
	dry := r.PostFormValue("dry") == "1"
	prefix, suffix := strings.TrimSpace(r.PostFormValue("prefix")), strings.TrimSpace(r.PostFormValue("suffix"))
	s.running, s.ran, s.dry, s.runErr, s.link, s.progress = true, true, dry, "", "", nil
	s.log.reset()
	name := s.s.Portfolio
	s.mu.Unlock()
	go func() {
		err := s.cfg.SetupGitHub(context.Background(), Run{Out: s.log, Portfolio: name, Dry: dry, Port: s.cfg.AppsPort,
			Prefix: prefix, Suffix: suffix,
			Open: func(u string) {
				s.mu.Lock()
				s.link = u
				s.mu.Unlock()
				fmt.Fprintf(s.log, "  waiting on you: open %s\n", u)
			},
			Event: s.event})
		s.mu.Lock()
		s.running, s.link = false, ""
		if err != nil {
			s.runErr = err.Error()
		}
		s.mu.Unlock()
	}()
	reply(w, map[string]any{"ok": true})
}

// event records an App's progress; a page the flow was waiting on is no longer
// waited on once its App moves.
func (s *server) event(e setupgh.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.State == "made" || e.State == "installed" || e.State == "failed" {
		s.link = ""
	}
	if e.State == "made" {
		s.appsMade = true
	}
	for i := range s.progress {
		if s.progress[i].Who == e.Who {
			if e.Perms == "" {
				e.Perms = s.progress[i].Perms
			}
			s.progress[i] = e
			return
		}
	}
	s.progress = append(s.progress, e)
}

// status is the run's progress, for the page's polling.
func (s *server) status(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	st := map[string]any{"running": s.running, "ran": s.ran, "dry": s.dry, "error": s.runErr, "log": s.log.String(),
		"apps": append([]setupgh.Event{}, s.progress...)}
	if s.link != "" {
		st["link"], st["label"] = s.link, linkLabel(s.link)
	}
	s.mu.Unlock()
	reply(w, st)
}

// linkLabel says what a page setup github opens is for.
func linkLabel(u string) string {
	if i := strings.Index(u, "/apps/"); i >= 0 && strings.Contains(u, "/installations/new") {
		slug := strings.Split(u[i+len("/apps/"):], "/")[0]
		return "Install " + slug + " on GitHub"
	}
	return "Create it on GitHub"
}

func (s *server) finish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	reply(w, map[string]any{"ok": true})
	s.once.Do(func() { close(s.done) })
}

// logBuf is setup github's output, kept for the page and copied to the terminal.
type logBuf struct {
	mu  sync.Mutex
	b   bytes.Buffer
	out io.Writer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.out != nil {
		_, _ = l.out.Write(p)
	}
	if l.b.Len() > 1<<20 {
		return len(p), nil
	}
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *logBuf) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b.Reset()
}
