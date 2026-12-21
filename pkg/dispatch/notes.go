package dispatch

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// notesHead starts the body of a run record that is still open: the item's
// private notes, before the run ends and RecordUsage writes the record over it.
const notesHead = "**Private notes** — "

// notesBody is an open run record's body.
func notesBody(ref string) string {
	return notesHead + ref + "\n\nThe item's private notes: what its boxes found broken or sensitive that is not " +
		"for the public item (refusals, missing permissions or credentials, failed infrastructure, security " +
		"concerns). Most items have none. When the run ends, the dispatcher writes its run record over this body " +
		"and closes it; the comments stay.\n"
}

// isNotes: the record is still the item's open notes, not a written run record.
func isNotes(rec *forgeapi.Issue) bool {
	return strings.HasPrefix(rec.Body, notesHead)
}

// notesIssue is the item REF's run record in the portfolio's inbox, opened as its
// private notes when there is none yet: the one issue its boxes may comment on
// outside the item, so what isn't for the public item has somewhere to go.
func (d *Dispatcher) notesIssue(ctx context.Context, ref string) (int, error) {
	if n, ok := d.notes[ref]; ok {
		return n, nil // the forge's search may not list an issue created moments ago
	}
	rec, err := d.RunRecord(ctx, ref)
	if err != nil {
		return 0, err
	}
	if rec == nil {
		if rec, err = d.F.CreateIssue(ctx, d.P.Owner, d.P.Inbox, recordHead+ref, notesBody(ref), d.Who.Guppi); err != nil {
			return 0, fmt.Errorf("opening %s's private notes in %s/%s: %w", ref, d.P.Owner, d.P.Inbox, err)
		}
	}
	if d.notes == nil {
		d.notes = map[string]int{}
	}
	d.notes[ref] = rec.Number
	return rec.Number, nil
}

// notesPrompt is the launch prompt's line naming the item's private notes.
func (d *Dispatcher) notesPrompt(n int) string {
	return fmt.Sprintf(" Private notes for this item: %s/%s#%s, only for something broken or sensitive "+
		"that must not go on the public item, as your rules say; most boxes post nothing there.", d.P.Owner,
		d.P.Inbox, strconv.Itoa(n))
}
