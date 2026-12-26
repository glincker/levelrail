package apiclient

import (
	"encoding/json"
	"testing"
)

func TestReachabilityVerdictFields(t *testing.T) {
	var r Reachability
	if err := json.Unmarshal([]byte(`{"verdict":"direct","next_step":"add a record"}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "direct" || r.NextStep != "add a record" {
		t.Fatalf("got %+v", r)
	}
}
