package policy

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/extend"
	"github.com/ekristen/guppi/pkg/forge"
)

// A portfolio's policy is the `policy:` block of portfolios/<name>.yaml, merged
// over the files it extends (pkg/extend).

// PortfoliosDir is where portfolios, and the files they extend, live.
const PortfoliosDir = "portfolios"

// ReadEffective is portfolio NAME's policy under configuration ROOT, as guppi and
// the personas read it: the portfolio file merged over what it extends (a
// mapping key by key, at any depth; a value or list replaced whole), and its
// policy: block taken out. Comments are kept, the portfolio's where it has its
// own.
//
// What the portfolio already says is filled in where the policy leaves it out:
// portfolio (the name), digest (the forge's kind and owner/inbox), and
// authorize.repos and merge.repos (owner/*).
func ReadEffective(root, name string) ([]byte, error) {
	dir := filepath.Join(root, PortfoliosDir)
	path := filepath.Join(dir, name+".yaml")
	pf, _, err := extend.Read(dir, path)
	if err != nil {
		return nil, err
	}
	key, pol := field(pf, "policy")
	if pol == nil || pol.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: needs a policy: block", path)
	}
	if err := fillDerived(root, name, pf, pol); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{pol}, HeadComment: key.HeadComment}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fillDerived sets, in POL, what portfolio NAME (the mapping PF) already says.
func fillDerived(root, name string, pf, pol *yaml.Node) error {
	scalar := func(k string) string {
		if _, v := field(pf, k); v != nil {
			return v.Value
		}
		return ""
	}
	owner, inbox := scalar("owner"), scalar("inbox")
	if _, v := field(pol, "portfolio"); v != nil {
		if v.Value != name {
			return fmt.Errorf("policy.portfolio %q: the portfolio is the file's name, %s", v.Value, name)
		}
	} else {
		pol.Content = append([]*yaml.Node{str("portfolio"), str(name)}, pol.Content...)
	}
	if _, d := field(pol, "digest"); d == nil && owner != "" && inbox != "" {
		f, err := forge.Load(root, scalar("forge"))
		if err != nil {
			return err
		}
		pol.Content = append(pol.Content, str("digest"), mapping("forge", str(f.Kind), "repo", str(owner+"/"+inbox)))
	}
	for _, section := range []string{"authorize", "merge"} {
		if owner == "" {
			break
		}
		_, sec := field(pol, section)
		if sec == nil {
			sec = mapping()
			pol.Content = append(pol.Content, str(section), sec)
		}
		if _, r := field(sec, "repos"); r == nil {
			list := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle,
				Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: owner + "/*", Style: yaml.DoubleQuotedStyle}}}
			sec.Content = append(sec.Content, str("repos"), list)
		}
	}
	// Whose code and issues are trusted default to the operator's approvers: a
	// newcomer names the people once, and a list set here is still wider or narrower.
	if as := approvers(pf, pol); len(as) > 0 {
		if _, v := field(pol, "trusted_code"); v == nil {
			pol.Content = append(pol.Content, str("trusted_code"), flowList(as))
		}
		_, auth := field(pol, "authorize")
		if auth == nil {
			auth = mapping()
			pol.Content = append(pol.Content, str("authorize"), auth)
		}
		if _, v := field(auth, "trusted_authors"); v == nil {
			auth.Content = append(auth.Content, str("trusted_authors"), flowList(as))
		}
	}
	return nil
}

// approvers are the portfolio's approvers as portfolio.Portfolio.Approvers reads
// them, from the mapping PF and its policy POL: operator.approvers, else
// human_reviewer, else the login a one-user handle mentions.
func approvers(pf, pol *yaml.Node) []string {
	_, op := field(pf, "operator")
	if op != nil && op.Kind == yaml.MappingNode {
		if _, as := field(op, "approvers"); as != nil && as.Kind == yaml.SequenceNode && len(as.Content) > 0 {
			var out []string
			for _, n := range as.Content {
				out = append(out, n.Value)
			}
			return out
		}
	}
	if _, hr := field(pol, "human_reviewer"); hr != nil && strings.Trim(hr.Value, `"'`) != "" {
		return []string{strings.Trim(hr.Value, `"'`)}
	}
	handle := ""
	switch {
	case op != nil && op.Kind == yaml.ScalarNode:
		handle = op.Value
	case op != nil && op.Kind == yaml.MappingNode:
		if _, h := field(op, "handle"); h != nil {
			handle = h.Value
		}
	}
	if l, ok := strings.CutPrefix(strings.TrimSpace(handle), "@"); ok && l != "" && !strings.ContainsAny(l, "/ ") {
		return []string{l}
	}
	return nil
}

func flowList(vs []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, v := range vs {
		n.Content = append(n.Content, str(v))
	}
	return n
}

// Wrap is a portfolio file whose policy block is BODY, a policy written flat: for
// tests and tools that only need a policy.
func Wrap(body string) []byte {
	var b strings.Builder
	b.WriteString("policy:\n")
	for _, l := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			b.WriteString(l + "\n")
			continue
		}
		b.WriteString("  " + l + "\n")
	}
	return []byte(b.String())
}

// field is mapping M's key node and value node for KEY, or nils.
func field(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if i := keyIndex(m, key); i >= 0 {
		return m.Content[i], m.Content[i+1]
	}
	return nil, nil
}

func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: s} }

func mapping(kv ...any) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i+1 < len(kv); i += 2 {
		m.Content = append(m.Content, str(kv[i].(string)), kv[i+1].(*yaml.Node))
	}
	return m
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}
