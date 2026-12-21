package persona

// Layering: a configuration is what is its own, over what guppi ships
// (pkg/defaults). Materialize writes the two as one tree, the tree the compiler
// and the checks read and the snapshot launches read, so what a box ran is in
// one place.
//
//   - Same path replaces: a configuration file under personas/, skills/ or roles/
//     is used instead of the shipped one at that path, whole.
//   - Additions: personas/<name>/local.md follows that persona's own files (and
//     local@<role>.md its variant's); personas/_shared/<fragment>.local.md follows
//     that fragment. The compiler appends them (render).
//   - Skills: skills/<name>/SKILL.local.md is put into that skill's SKILL.md, ahead
//     of its closing "## Prohibited" section; skills/shipped.yaml's `keep` (all,
//     none, or a list) says which shipped skills there are at all. A skill of the
//     configuration's own is written whatever it says.
//   - persona.yaml merges: the configuration's is read over the shipped one with
//     pkg/extend's merge, so it usually holds only identity:.
//   - from: <persona> starts a persona from a shipped persona's files and
//     settings, then layers its own; one level only.
//
// Only personas that hold a stage in some portfolio are built: the rest of the
// shipped roster costs nothing.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/defaults"
	"github.com/ekristen/guppi/pkg/extend"
	"github.com/ekristen/guppi/pkg/forge"
	"github.com/ekristen/guppi/pkg/portfolio"
)

const (
	// localFile follows a persona's own files; localSuffix follows a shared fragment.
	localFile   = "local.md"
	localSuffix = ".local.md"
	// skillLocal adds to a skill's SKILL.md, as local.md does to a persona.
	skillLocal = "SKILL.local.md"
	// ShippedSkillsFile, under skills/, says which shipped skills a
	// configuration keeps.
	ShippedSkillsFile = "shipped.yaml"
	// legacyLocal is the overlay directory the additions replaced.
	legacyLocal = "local"
)

// Materialize writes into DST the configuration under ROOT layered over SHIPPED
// (defaults.FS in a build): the inputs a compile reads, as one tree. ROOT is only
// read. It returns what the check should warn about.
func Materialize(root, dst string, shipped fs.FS) ([]string, error) {
	if info, err := os.Stat(filepath.Join(root, legacyLocal)); err == nil && info.IsDir() {
		return nil, fmt.Errorf("%s/ is no longer read: move local/<persona>.md to personas/<persona>/%s and "+
			"local/_shared/<fragment>.md to personas/_shared/<fragment>%s", legacyLocal, localFile, localSuffix)
	}
	var own []string
	for _, p := range config.Seeded {
		if !slices.Contains(defaults.Layered, p) {
			own = append(own, p)
		}
	}
	if err := config.CopyPaths(root, dst, own); err != nil {
		return nil, err
	}
	// Skills, roles and the shared fragments: the shipped ones (the skills
	// skills/shipped.yaml keeps), then the configuration's file by file, then the
	// skills' additions.
	for _, dir := range []string{skillsDir, rolesDir, path.Join("personas", "_shared")} {
		var err error
		if dir == skillsDir {
			err = writeShippedSkills(root, shipped, filepath.Join(dst, dir))
		} else {
			err = writeShipped(shipped, dir, filepath.Join(dst, dir))
		}
		if err != nil {
			return nil, err
		}
		if err := copyOver(filepath.Join(root, dir), filepath.Join(dst, dir)); err != nil {
			return nil, err
		}
	}
	if err := addToSkills(filepath.Join(dst, skillsDir)); err != nil {
		return nil, err
	}
	if err := fillForgeHosts(root, filepath.Join(dst, rolesDir)); err != nil {
		return nil, err
	}
	return materializePersonas(root, dst, shipped)
}

// materializePersonas writes every persona a portfolio stages into DST, and warns
// of the configuration's personas none does.
func materializePersonas(root, dst string, shipped fs.FS) ([]string, error) {
	staged, err := portfolio.Staged(root)
	if err != nil {
		return nil, err
	}
	var warnings []string
	own, err := configPersonas(root)
	if err != nil {
		return nil, err
	}
	for _, n := range own {
		if !slices.Contains(staged, n) {
			warnings = append(warnings, fmt.Sprintf("personas/%s: holds no stage in any portfolio, so it isn't built", n))
		}
	}
	var errs []error
	for _, n := range staged {
		if err := materializePersona(root, dst, shipped, n); err != nil {
			errs = append(errs, err)
		}
	}
	return warnings, errors.Join(errs...)
}

// configPersonas is every persona directory of the configuration under ROOT.
func configPersonas(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "personas"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "_") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// shippedPersona reads the shipped personas/NAME/persona.yaml; nil when guppi ships
// no such persona.
func shippedPersona(shipped fs.FS, name string) (*yaml.Node, error) {
	b, err := fs.ReadFile(shipped, path.Join("personas", name, "persona.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return mapping(b, "shipped personas/"+name+"/persona.yaml")
}

func mapping(b []byte, what string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: not a mapping", what)
	}
	return doc.Content[0], nil
}

// materializePersona writes persona NAME into DST: the shipped persona it comes
// from (from:), the shipped persona of its name, then the configuration's, file
// by file, with persona.yaml merged in that order.
func materializePersona(root, dst string, shipped fs.FS, name string) error {
	where := "personas/" + name
	ship, err := shippedPersona(shipped, name)
	if err != nil {
		return err
	}
	cdir := filepath.Join(root, "personas", name)
	var conf *yaml.Node
	if b, err := os.ReadFile(filepath.Join(cdir, "persona.yaml")); err == nil {
		if conf, err = mapping(b, where+"/persona.yaml"); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, statErr := os.Stat(cdir)
	if ship == nil && conf == nil {
		if statErr == nil {
			return fmt.Errorf("%s: no persona.yaml, and guppi ships no persona %s", where, name)
		}
		return fmt.Errorf("%s: a portfolio stages it, and it is neither shipped with guppi nor in the "+
			"configuration (personas/%s/persona.yaml)", where, name)
	}
	from, base, err := resolveFrom(shipped, name, ship, conf)
	if err != nil {
		return err
	}

	out := filepath.Join(dst, "personas", name)
	if from != "" {
		if err := writeShipped(shipped, path.Join("personas", from), out); err != nil {
			return err
		}
	}
	if ship != nil {
		if err := writeShipped(shipped, path.Join("personas", name), out); err != nil {
			return err
		}
	}
	if err := copyOver(cdir, out); err != nil {
		return err
	}

	b, err := mergePersona(from, base, ship, conf)
	if err != nil {
		return fmt.Errorf("%s/persona.yaml: %w", where, err)
	}
	return os.WriteFile(filepath.Join(out, "persona.yaml"), b, 0o644) //nolint:gosec // configuration
}

// resolveFrom is the shipped persona persona NAME comes from (its configuration's
// from:, else the shipped one's) and its persona.yaml; "" and nil for none.
func resolveFrom(shipped fs.FS, name string, ship, conf *yaml.Node) (string, *yaml.Node, error) {
	where := "personas/" + name
	from := scalar(conf, "from")
	if from == "" {
		from = scalar(ship, "from")
	}
	if from == "" {
		return "", nil, nil
	}
	if from == name {
		return "", nil, fmt.Errorf("%s: from: names itself", where)
	}
	base, err := shippedPersona(shipped, from)
	if err != nil {
		return "", nil, err
	}
	if base == nil {
		return "", nil, fmt.Errorf("%s: from: %s, which guppi doesn't ship (from: names a shipped persona)", where, from)
	}
	if f := scalar(base, "from"); f != "" {
		return "", nil, fmt.Errorf("%s: from: %s, which is itself from %s; from: is one level", where, from, f)
	}
	return from, base, nil
}

// mergePersona is persona.yaml as the build writes it: LAYERS (the from:
// persona's, the shipped one's, the configuration's; nil where there is none)
// merged in order, from: FROM, and each identity's roles filled in.
func mergePersona(from string, layers ...*yaml.Node) ([]byte, error) {
	merged := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, n := range layers {
		if n == nil {
			continue
		}
		if err := extend.Merge(merged, withoutKey(n, "from")); err != nil {
			return nil, err
		}
	}
	if from != "" {
		merged.Content = append([]*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "from"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: from},
		}, merged.Content...)
	}
	fillForgeRoles(merged)
	return yaml.Marshal(merged)
}

// fillForgeRoles gives each identity of persona.yaml M that names no role (or no
// alt_roles) the one forge_roles says for its forge: the job's roles are the
// persona's, the identity the operator's.
func fillForgeRoles(m *yaml.Node) {
	fr, ids := value(m, "forge_roles"), value(m, "identity")
	if fr == nil || ids == nil || ids.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(ids.Content); i += 2 {
		id, def := ids.Content[i+1], value(fr, ids.Content[i].Value)
		if id.Kind != yaml.MappingNode || def == nil {
			continue
		}
		for _, k := range []string{"role", "alt_roles"} {
			if v := value(def, k); v != nil && value(id, k) == nil {
				id.Content = append(id.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, v)
			}
		}
	}
}

func value(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalar(m *yaml.Node, key string) string {
	if v := value(m, key); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

func withoutKey(m *yaml.Node, key string) *yaml.Node {
	c := *m
	c.Content = nil
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			c.Content = append(c.Content, m.Content[i], m.Content[i+1])
		}
	}
	return &c
}

// writeShipped writes the shipped directory DIR (slash-separated, under SHIPPED)
// into OUT, without its persona.yaml (merged, not copied).
func writeShipped(shipped fs.FS, dir, out string) error {
	err := fs.WalkDir(shipped, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, dir), "/")
		if d.IsDir() || (rel == "persona.yaml" && strings.HasPrefix(dir, "personas/")) {
			return nil
		}
		b, err := fs.ReadFile(shipped, p)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(out, filepath.FromSlash(rel)), b, strings.HasSuffix(p, ".sh"))
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// writeShippedSkills writes into OUT the shipped skills the configuration under
// ROOT keeps: every one, unless skills/shipped.yaml says `keep: none` or lists
// the ones to keep.
func writeShippedSkills(root string, shipped fs.FS, out string) error {
	keep, err := keptSkills(root, shipped)
	if err != nil {
		return err
	}
	for _, name := range keep {
		if err := writeShipped(shipped, path.Join(skillsDir, name), filepath.Join(out, name)); err != nil {
			return err
		}
	}
	return nil
}

// keptSkills is the names of the shipped skills the configuration under ROOT
// keeps, sorted: skills/shipped.yaml's `keep`, which is all (the default, also
// with no file), none, or a list of shipped skills.
func keptSkills(root string, shipped fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(shipped, skillsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var all []string
	for _, e := range entries {
		if e.IsDir() {
			all = append(all, e.Name())
		}
	}
	p := path.Join(skillsDir, ShippedSkillsFile)
	k, err := readKeep(filepath.Join(root, filepath.FromSlash(p)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	switch {
	case k.Kind == 0, k.Kind == yaml.ScalarNode && k.Value == "all":
		return all, nil
	case k.Kind == yaml.ScalarNode && k.Value == "none":
		return nil, nil
	case k.Kind != yaml.SequenceNode:
		return nil, fmt.Errorf("%s: keep is all, none, or a list of shipped skills", p)
	}
	var keep []string
	for _, n := range k.Content {
		if n.Kind != yaml.ScalarNode || !slices.Contains(all, n.Value) {
			return nil, fmt.Errorf("%s: guppi ships no skill %q (it ships %s)", p, n.Value, strings.Join(all, ", "))
		}
		if !slices.Contains(keep, n.Value) {
			keep = append(keep, n.Value)
		}
	}
	slices.Sort(keep)
	return keep, nil
}

// readKeep is the keep node of the skills/shipped.yaml at P; a zero node when
// there is no such file, or it sets no keep.
func readKeep(p string) (yaml.Node, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return yaml.Node{}, nil
	}
	if err != nil {
		return yaml.Node{}, err
	}
	var doc struct {
		Keep yaml.Node `yaml:"keep"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return yaml.Node{}, err
	}
	return doc.Keep, nil
}

// addToSkills folds each skill's addition under DIR, <skill>/SKILL.local.md, into
// its SKILL.md: ahead of the closing "## Prohibited" section when it has one (so
// the skill still ends with it), else at the end. The configuration's
// skills/shipped.yaml is no skill, and goes too.
func addToSkills(dir string) error {
	if err := os.Remove(filepath.Join(dir, ShippedSkillsFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	adds, err := filepath.Glob(filepath.Join(dir, "*", skillLocal))
	if err != nil {
		return err
	}
	for _, add := range adds {
		name := filepath.Base(filepath.Dir(add))
		skill := filepath.Join(filepath.Dir(add), "SKILL.md")
		base, err := os.ReadFile(skill)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("skills/%s/%s: no skill %s to add to (guppi ships none, or skills/%s drops it)",
				name, skillLocal, name, ShippedSkillsFile)
		}
		if err != nil {
			return err
		}
		more, err := os.ReadFile(add)
		if err != nil {
			return err
		}
		more = append(bytes.TrimRight(more, "\n"), '\n', '\n')
		var at int
		if ms := reProhibited.FindAllIndex(base, -1); len(ms) > 0 {
			at = ms[len(ms)-1][0]
		} else {
			base = append(bytes.TrimRight(base, "\n"), '\n', '\n')
			at = len(base)
		}
		out := append(append(append([]byte{}, base[:at]...), more...), base[at:]...)
		out = append(bytes.TrimRight(out, "\n"), '\n')
		if err := os.WriteFile(skill, out, 0o644); err != nil { //nolint:gosec // a skill others read
			return err
		}
		if err := os.Remove(add); err != nil {
			return err
		}
	}
	return nil
}

// copyOver copies the configuration's directory SRC over OUT, file by file, but
// persona.yaml (merged) and the generated roles.
func copyOver(src, out string) error {
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if isGenerated(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "persona.yaml" && filepath.Base(filepath.Dir(src)) == "personas" {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // the configuration's own files, copied into a scratch tree
		if err != nil {
			return err
		}
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(out, rel), b, info.Mode()&0o111 != 0)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func writeFile(p string, b []byte, exec bool) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	return os.WriteFile(p, b, mode) //nolint:gosec // a path under the scratch tree the build made
}

// forgeHostParam names, in a role's hosts, the host of the configuration's one
// forge of a kind: ${forgejo_host}. Shipped roles can't know it; the build fills
// it in before anything reads the roles.
func forgeHostParam(kind string) string { return "${" + kind + "_host}" }

// fillForgeHosts fills every ${<kind>_host} in the roles under DIR with the host
// of the configuration's one forge of that kind (under ROOT). One left where there
// is no such forge is never reached: no identity holds a role on it.
func fillForgeHosts(root, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		out := b
		for _, kind := range forgeOrder {
			param := []byte(forgeHostParam(kind))
			if !bytes.Contains(out, param) {
				continue
			}
			host, err := forge.DefaultHost(root, kind)
			if err != nil {
				continue
			}
			out = bytes.ReplaceAll(out, param, []byte(host))
		}
		if !bytes.Equal(out, b) {
			if err := os.WriteFile(f, out, 0o644); err != nil { //nolint:gosec // configuration
				return err
			}
		}
	}
	return nil
}
