package tui

import (
	"context"
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/ekristen/guppi/pkg/api"
	"github.com/ekristen/guppi/pkg/rex"
	"github.com/ekristen/guppi/pkg/state"
)

// Options configure Run.
type Options struct {
	Socket string
	// Rex sends Program Status Protocol records (OSC 7501) when stdout is a
	// terminal. Terminals that don't know the sequence ignore it.
	Rex bool
	// Demo shows DemoSnapshot instead of the daemon's picture, and changes nothing.
	Demo bool
}

// demoSrc refuses pause and resume: the demo has no policy to change.
type demoSrc struct{}

func (demoSrc) Pause(context.Context) (*state.Snapshot, error) {
	return nil, errors.New("this is the demo; nothing to pause")
}

func (demoSrc) Resume(context.Context) (*state.Snapshot, error) {
	return nil, errors.New("this is the demo; nothing to resume")
}

// Run shows the dashboard until the user quits or ctx ends.
//
// Rex records go through Bubble Tea's own output (tea.Raw), so they are written
// between frames by the program's writer and never interleave with a render. On
// quit, after the program has given the terminal back, every record is cleared.
func Run(ctx context.Context, o Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var src Source
	var ch <-chan state.Change
	if o.Demo {
		demo := make(chan state.Change, 1)
		demo <- state.Change{Snapshot: DemoSnapshot(time.Now())}
		src, ch = demoSrc{}, demo
	} else {
		c := api.NewClient(o.Socket)
		w, err := c.Watch(ctx)
		if err != nil {
			return err
		}
		src, ch = c, w
	}
	var rep *rex.Reporter
	fd := int(os.Stdout.Fd()) //nolint:gosec // a file descriptor fits an int
	if o.Rex && term.IsTerminal(fd) {
		rep = rex.NewReporter()
	}
	p := tea.NewProgram(New(src, ch, rep), tea.WithContext(ctx))
	_, err := p.Run()
	if rep != nil {
		_, _ = os.Stdout.WriteString(rep.Reset())
	}
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}
