package setupgh

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Identity is what an App made for a persona or the dispatcher writes into the
// configuration.
type Identity struct {
	Login    string // <slug>[bot]
	ClientID string
	AppID    int64
	Name     string // the App's name
	Email    string // <bot id>+<slug>[bot]@users.noreply.github.com; empty when the bot ID wasn't found
}

// WritePersona sets identity.github in ROOT's personas/NAME/persona.yaml (made
// if missing): account, app and git_author; other keys and comments stay.
func WritePersona(root, name string, id Identity) error {
	path := filepath.Join(root, "personas", name, "persona.yaml")
	data, err := os.ReadFile(path) //nolint:gosec // the configuration
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var doc yaml.Node
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	top := doc.Content[0]
	if top.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: not a mapping", path)
	}
	ident := child(top, "identity")
	gh := child(ident, "github")
	for i := 0; i+1 < len(ident.Content); i += 2 {
		if ident.Content[i].Value == "github" {
			ident.Content[i].HeadComment = "# Its GitHub App, made by guppi setup github."
		}
	}
	gh.Style = 0 // block, even if it was {account: ...}
	set(gh, "account", id.Login, fmt.Sprintf("App %s (id %d), made by guppi setup github", id.Name, id.AppID))
	set(gh, "app", id.ClientID, "client ID; key: .keys/"+strings.TrimSuffix(id.Login, "[bot]")+".app.pem")
	if id.Email != "" {
		ga := child(gh, "git_author")
		ga.Style = 0
		set(ga, "name", id.Login, "")
		set(ga, "email", id.Email, "")
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // configuration
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644) //nolint:gosec // configuration, no secrets
}

// child is M's mapping under KEY, made if missing (or if it was null).
func child(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			v := m.Content[i+1]
			if v.Kind != yaml.MappingNode {
				*v = yaml.Node{Kind: yaml.MappingNode, HeadComment: v.HeadComment, LineComment: v.LineComment}
			}
			return v
		}
	}
	v := &yaml.Node{Kind: yaml.MappingNode}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
	return v
}

// set puts KEY: VALUE (quoted) in mapping M, with a line comment when given.
func set(m *yaml.Node, key, value, comment string) {
	v := &yaml.Node{Kind: yaml.ScalarNode, Value: value, Style: yaml.DoubleQuotedStyle, LineComment: comment}
	if comment != "" {
		v.LineComment = "# " + comment
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
}

var (
	reCommentedDispatcher = regexp.MustCompile(`(?m)^#\s*(dispatcher_(account|app):|guppi.s own GitHub App, which it dispatches).*\n`)
	reDispatcherLine      = regexp.MustCompile(`(?m)^dispatcher:.*\n`)
)

// WriteDispatcher sets dispatcher_account and dispatcher_app in ROOT's
// portfolios/PORTFOLIO.yaml, by line, so the file is otherwise untouched: an
// existing key is replaced, a commented-out one (the starter's) removed, and
// new ones go after dispatcher:.
func WriteDispatcher(root, portfolio string, id Identity) error {
	path := filepath.Join(root, "portfolios", portfolio+".yaml")
	data, err := os.ReadFile(path) //nolint:gosec // the configuration
	if err != nil {
		return err
	}
	s := reCommentedDispatcher.ReplaceAllString(string(data), "")
	lines := map[string]string{
		"dispatcher_account": fmt.Sprintf("dispatcher_account: %q   # App %s (id %d), made by guppi setup github", id.Login,
			id.Name, id.AppID),
		"dispatcher_app": fmt.Sprintf("dispatcher_app: %q   # client ID; key: .keys/%s.app.pem", id.ClientID,
			strings.TrimSuffix(id.Login, "[bot]")),
	}
	var add string
	for _, k := range []string{"dispatcher_account", "dispatcher_app"} {
		re := regexp.MustCompile(`(?m)^` + k + `:.*$`)
		if re.MatchString(s) {
			s = re.ReplaceAllLiteralString(s, lines[k])
		} else {
			add += lines[k] + "\n"
		}
	}
	if add != "" {
		if loc := reDispatcherLine.FindStringIndex(s); loc != nil {
			s = s[:loc[1]] + add + s[loc[1]:]
		} else {
			if !strings.HasSuffix(s, "\n") {
				s += "\n"
			}
			s += add
		}
	}
	return os.WriteFile(path, []byte(s), 0o644) //nolint:gosec // configuration
}

// WriteKey writes an App's private key to ROOT's .keys/<slug>.app.pem, 0600,
// refusing to replace one.
func WriteKey(root, slug, pem string) (string, error) {
	dir := filepath.Join(root, ".keys")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, slug+".app.pem")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // our own path
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(pem); err != nil {
		_ = f.Close()
		return "", err
	}
	return path, f.Close()
}
