package dispatch

import (
	"testing"
	"time"
)

// The digest slots are wall-clock hours, on daylight-saving days too.
func TestSlotTimesDST(t *testing.T) {
	loc, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Skip(err)
	}
	for _, day := range []string{"2027-03-14", "2027-11-07", "2026-12-11"} {
		d, _ := time.ParseInLocation("2006-01-02", day, loc)
		for i, s := range slotTimes(d) {
			if i%2 == 1 {
				continue // the day before's slot
			}
			if h := s.Hour(); h != Slots[i/2] {
				t.Errorf("%s: slot %d at %s, want %d:00", day, i/2, s, Slots[i/2])
			}
		}
	}
}
