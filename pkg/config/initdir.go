package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ekristen/guppi/pkg/defaults"
)

// Seeded is the configuration guppi reads, which `guppi config init` copies from
// another configuration, and nothing else (no scripts, docs other than the label
// table, refs, dist or state).
var Seeded = []string{"personas", "skills", "roles", "portfolios", "forges", "usage.json"}

// SeededKeys are the tokens guppi itself writes with: its own.
// Persona tokens stay discobox secrets.
var SeededKeys = []string{"forgejo-guppi-token"}

// Gitignore keeps what must never reach the configuration's remote out of git:
// tokens, compiled output, and the files of the tmux guppi that used this
// directory before (its auth, identity and TLS keys).
const Gitignore = `# Written by guppi config init. The configuration is versioned; these are not.

# Tokens and keys: never committed
.keys/
*.pem
*.key
.env
.env.*

# Compiled output: guppi builds into ~/.cache/guppi, never here. These are
# what a compile in this directory would write.
dist/
roles/projects/

# The tmux guppi's files, from before this directory held guppi's configuration
auth.json
identity.json
peers.json*
preferences.json
copilot-hook.sh
tls/
`

// InitResult says what Init did.
type InitResult struct {
	Copied  []string // configuration paths copied
	Keys    []string // tokens copied into .keys/
	Missing []string // tokens the checkout didn't have
}

// Init copies the configuration from the checkout FROM into the configuration
// directory DIR, which may already hold other files (none of Seeded). FROM is only
// read. Tokens go to DIR/.keys (0700, files 0600); .gitignore is written if absent.
func Init(from, dir string) (*InitResult, error) {
	from, err := filepath.Abs(from)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if from == dir {
		return nil, fmt.Errorf("--from and the configuration directory are both %s", dir)
	}
	if _, err := os.Stat(filepath.Join(from, "portfolios")); err != nil {
		return nil, fmt.Errorf("%s holds no configuration (no portfolios/)", from)
	}
	for _, p := range Seeded {
		if _, err := os.Lstat(filepath.Join(dir, p)); err == nil {
			return nil, fmt.Errorf("%s already has %s; init copies into a directory without a configuration", dir, p)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	res := &InitResult{}
	for _, p := range Seeded {
		src := filepath.Join(from, p)
		if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := copyTree(src, filepath.Join(dir, p)); err != nil {
			return nil, fmt.Errorf("copying %s: %w", p, err)
		}
		res.Copied = append(res.Copied, p)
	}
	keys := filepath.Join(dir, ".keys")
	if err := os.MkdirAll(keys, 0o700); err != nil {
		return nil, err
	}
	for _, k := range SeededKeys {
		dst := filepath.Join(keys, k)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(from, ".keys", k))
		if err != nil {
			res.Missing = append(res.Missing, k)
			continue
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			return nil, err
		}
		res.Keys = append(res.Keys, k)
	}
	gi := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(gi); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(gi, []byte(Gitignore), 0o644); err != nil { //nolint:gosec // not a secret
			return nil, err
		}
	}
	return res, nil
}

// Generated is what a compile writes inside the configuration's inputs: the
// per-project roles. It is output, not input: never copied or hashed.
const Generated = "roles/projects"

// copyTree copies a file or directory, following symlinks, skipping .git and
// Python caches, keeping the executable bit.
func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode())
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		name := d.Name()
		if d.IsDir() && (name == ".git" || name == "__pycache__" || isGenerated(p)) {
			return filepath.SkipDir
		}
		if strings.HasSuffix(name, ".pyc") {
			return nil
		}
		out := filepath.Join(dst, rel)
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			if d.Type()&fs.ModeSymlink != 0 {
				return copyTree(p, out)
			}
			return os.MkdirAll(out, 0o755) //nolint:gosec // configuration, not secrets
		}
		return copyFile(p, out, fi.Mode())
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // configuration
		return err
	}
	perm := fs.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	return os.WriteFile(dst, b, perm)
}

// CopyInputs copies the configuration's inputs (Seeded, without Generated) from
// FROM to TO, for compiling and checking apart from the configuration.
func CopyInputs(from, to string) error { return CopyPaths(from, to, Seeded) }

// CopyPaths copies PATHS (files or directories, without Generated) from FROM to TO;
// a path FROM lacks is skipped.
func CopyPaths(from, to string, paths []string) error {
	for _, p := range paths {
		src := filepath.Join(from, p)
		if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := copyTree(src, filepath.Join(to, p)); err != nil {
			return fmt.Errorf("copying %s: %w", p, err)
		}
	}
	return nil
}

// InputsHash is a hash of the configuration's inputs (Seeded) under ROOT, names,
// modes and contents, and of the tree guppi ships (defaults.Hash): it changes when
// anything a compile reads changes, an upgrade of guppi included.
func InputsHash(root string) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "shipped\x00%s\x00", defaults.Hash())
	for _, p := range Seeded {
		base := filepath.Join(root, p)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				if d.Name() == ".git" || isGenerated(path) {
					return filepath.SkipDir
				}
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			fmt.Fprintf(h, "%s\x00%d\x00", rel, len(b))
			h.Write(b)
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// isGenerated says whether path is a configuration's generated roles directory.
func isGenerated(path string) bool {
	return filepath.Base(path) == "projects" && filepath.Base(filepath.Dir(path)) == "roles"
}
