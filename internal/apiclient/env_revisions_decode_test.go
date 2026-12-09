package apiclient

import (
	"encoding/json"
	"testing"
)

func TestEnvRevisionDiffDecodesUnreadableBool(t *testing.T) {
	var d EnvRevisionDiff
	if err := json.Unmarshal([]byte(`{"from":1,"to":2,"added":["A"],"removed":[],"changed":[],"unreadable":true}`), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Unreadable || len(d.Added) != 1 {
		t.Fatalf("unexpected decode: %+v", d)
	}
}
