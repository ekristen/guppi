package usage

import (
	"encoding/json"
	"testing"
)

func TestWindowsShape(t *testing.T) {
	b, _ := json.Marshal(Windows{Summary: "no readings"})
	if string(b) != `{"summary":"no readings"}` {
		t.Errorf("no readings: %s", b)
	}
	b, _ = json.Marshal(Windows{Start: "a", End: "b", Summary: "s"})
	want := `{"start":"a","end":"b","shared_with":[],"overlap_known":false,"5h":null,"7d":null,"summary":"s"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestASCIIJSON(t *testing.T) {
	b, _ := json.Marshal(map[string]string{"s": "5h 3%→7% 🙂"})
	got := string(asciiJSON(b))
	if got != `{"s":"5h 3%\u21927% \ud83d\ude42"}` {
		t.Errorf("got %q", got)
	}
	var back map[string]string
	if err := json.Unmarshal([]byte(got), &back); err != nil || back["s"] != "5h 3%→7% 🙂" {
		t.Errorf("round trip: %v %v", back, err)
	}
}
