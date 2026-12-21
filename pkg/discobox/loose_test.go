package discobox

import (
	"encoding/json"
	"testing"
)

func TestLooseDecode(t *testing.T) {
	var b rawBox
	in := `{"id":"sbx_1","createdAt":"","meta":{"tags":{"persona":"bob","n":3,"x":null}},
	        "runtime":{"agentStatus":{"sessions":[{"programStatus":{"state":"idle","reportedAt":"yesterday"}}]}}}`
	if err := json.Unmarshal([]byte(in), &b); err != nil {
		t.Fatal(err)
	}
	if !b.CreatedAt.IsZero() || !b.Runtime.AgentStatus.Sessions[0].ProgramStatus.ReportedAt.IsZero() {
		t.Error("bad timestamps should read as zero")
	}
	if b.Meta.Tags["persona"] != "bob" || b.Meta.Tags["n"] != "3" {
		t.Errorf("tags: %v", b.Meta.Tags)
	}
	if _, ok := b.Meta.Tags["x"]; ok {
		t.Error("a null tag should be dropped")
	}
	var ok rawBox
	if err := json.Unmarshal([]byte(`{"createdAt":"2026-12-11T14:00:00-07:00"}`), &ok); err != nil || ok.CreatedAt.IsZero() {
		t.Errorf("a good timestamp: %v %v", ok.CreatedAt, err)
	}
}
