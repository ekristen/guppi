package dispatch

import (
	"fmt"
	"io"
	"strings"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/persona"
)

// Recompile builds the configuration into the cache (persona.Build) when its
// inputs changed since the last build this process made (always on the first
// call, so a start compiles). A change that fails the check is reported and not
// installed, and dispatch goes on with the last good dist/; it isn't retried until
// the inputs change again. It is called between passes, so no launch reads dist/
// while it changes. It returns whether it installed a build.
func (d *Dispatcher) Recompile() (bool, error) {
	root := config.Root()
	h, err := config.InputsHash(root)
	if err != nil {
		return false, err
	}
	if h == d.cfgHash {
		return false, restamp(root, h)
	}
	rep, err := persona.Build(root, config.CacheDir(), true, io.Discard)
	if err != nil {
		return false, err
	}
	d.cfgHash = h
	if len(rep.Errors) > 0 {
		show := rep.Errors
		if len(show) > 5 {
			show = append(show[:5:5], fmt.Sprintf("... and %d more", len(rep.Errors)-5))
		}
		return false, fmt.Errorf("configuration has %d errors, keeping the last compile (guppi config check):\n  %s",
			len(rep.Errors), strings.Join(show, "\n  "))
	}
	return true, nil
}

// restamp keeps the installed build's record in step with git when the inputs
// haven't changed but their commit has: an edit that was built dirty and is now
// committed as it was built is that commit's build, and boxes launched from here
// on are tagged with it.
func restamp(root, inputs string) error {
	cache := config.CacheDir()
	info, err := persona.ReadBuildInfo(cache)
	if err != nil || info.Inputs != inputs {
		return err
	}
	commit, dirty, err := config.Version(root)
	if err != nil || (commit == info.Commit && dirty == info.Dirty) {
		return err
	}
	info.Commit, info.Dirty = commit, dirty
	return persona.WriteBuildInfo(cache, info)
}
