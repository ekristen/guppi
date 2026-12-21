// Package config holds the paths guppi reads and writes: the configuration directory
// (personas, skills, roles, portfolios with their policies and projects, forges,
// usage.json, tokens in .keys/; ~/.config/guppi unless --root or GUPPI_ROOT names
// another), the cache it compiles into (dist/) and the state directory (the box log, the
// usage ledger, the watch lock).
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

var (
	root      = "."
	portfolio = "lab"
)

// SetPortfolio sets the portfolio guppi runs: portfolios/<name>.yaml, its policy
// included. One process runs one portfolio.
func SetPortfolio(name string) { portfolio = name }

// Portfolio is the portfolio guppi runs.
func Portfolio() string { return portfolio }

// PolicyFile is the file holding the portfolio's policy: portfolios/<portfolio>.yaml.
func PolicyFile() string { return filepath.Join(root, "portfolios", portfolio+".yaml") }

// DefaultRoot is the configuration directory when none is named:
// $XDG_CONFIG_HOME/guppi, else ~/.config/guppi.
func DefaultRoot() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "guppi")
}

// SetRoot sets the configuration directory.
func SetRoot(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	root = abs
	return nil
}

// CheckRoot reports whether the root holds a configuration with the portfolio's
// policy.
func CheckRoot() error {
	if _, err := os.Stat(PolicyFile()); err != nil {
		return fmt.Errorf("%s holds no configuration for portfolio %s (no portfolios/%s.yaml): `guppi config init "+
			"--from CHECKOUT` copies one in, or pass --root or set GUPPI_ROOT", root, portfolio, portfolio)
	}
	return nil
}

// Root is the configuration directory.
func Root() string { return root }

// KeyPath is a file under .keys/.
func KeyPath(name string) string { return filepath.Join(root, ".keys", name) }

var cache = ""

// SetCache sets the cache directory (tests); empty means the default.
func SetCache(dir string) { cache = dir }

// CacheDir holds what guppi compiles from the configuration, which it can rebuild
// at any time: $GUPPI_CACHE, else $XDG_CACHE_HOME/guppi, else ~/.cache/guppi.
func CacheDir() string {
	if cache != "" {
		return cache
	}
	if d := os.Getenv("GUPPI_CACHE"); d != "" {
		return d
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "guppi")
}

// DistDir is the compiled personas: dist/<persona>/ under the cache.
func DistDir() string { return filepath.Join(CacheDir(), "dist") }

// SnapshotDir is the configuration as the installed build checked it: its inputs
// (Seeded), copied into the cache with dist/. Launches read personas, roles and the
// portfolio from here, so an edit that fails the check reaches no box. The policy,
// usage budget and tokens are read live from the configuration (Root).
func SnapshotDir() string { return filepath.Join(CacheDir(), "config") }

// LaunchScript is a persona's generated launch.sh.
func LaunchScript(persona string) string { return filepath.Join(DistDir(), persona, "launch.sh") }

// StateDir is where the box log, usage ledger and locks live: $GUPPI_STATE,
// else stateHome().
func StateDir() string {
	if d := os.Getenv("GUPPI_STATE"); d != "" {
		return d
	}
	return stateHome()
}

// stateHome is $XDG_STATE_HOME/guppi (~/.local/state/guppi).
func stateHome() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "guppi")
}

// LedgerPath is the usage ledger ($CLAUDE_USAGE_LEDGER overrides it).
func LedgerPath() string {
	if p := os.Getenv("CLAUDE_USAGE_LEDGER"); p != "" {
		return p
	}
	// Not StateDir: claude-usage and the digest read the ledger here whatever
	// GUPPI_STATE says (only the box log follows that).
	return filepath.Join(WatchLockDir(), "usage.jsonl")
}

// WatchLockDir is where the watch's lock lives, whatever GUPPI_STATE says, so
// two watches always exclude each other.
func WatchLockDir() string { return stateHome() }

// UsageConfigPath is usage.json, the usage budget ($CLAUDE_USAGE_CONFIG overrides it).
func UsageConfigPath() string {
	if p := os.Getenv("CLAUDE_USAGE_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(root, "usage.json")
}

// SocketPath is the daemon's control socket, which the TUI reads.
func SocketPath() string {
	if p := os.Getenv("GUPPI_SOCKET"); p != "" {
		return p
	}
	return filepath.Join(StateDir(), "guppi-"+portfolio+".sock")
}
