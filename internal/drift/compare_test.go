package drift

import (
	"testing"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/proxyroutes"
)

func TestCompare(t *testing.T) {
	if ClassRuntime != core.DriftClassRuntime || ClassRoute != core.DriftClassRoute || ClassUnknown != core.DriftClassUnknown {
		t.Fatal("classes differ from the ones the judge reads")
	}
	found := Runtime("web", []Pending{{Kind: "env", Keys: []string{"PORT"}}})
	if r, ok := Route("a.example.com", "web", proxyroutes.StateStale, ""); ok {
		found = append(found, r)
	}
	if r, ok := Route("b.example.com", "web", proxyroutes.StateError, "boom"); ok {
		found = append(found, r)
	}
	if _, ok := Route("c.example.com", "web", proxyroutes.StateWritten, ""); ok {
		t.Fatal("a written route is not drift")
	}
	got := Finalize(append(found, Unknown(ResourceApp, "zed", "zed")), core.Drifts())
	if len(got) != 4 {
		t.Fatalf("findings = %d, want 4", len(got))
	}
	for _, f := range got {
		if f.ID == "" || f.Explanation == "" {
			t.Errorf("%s: missing id or explanation: %+v", f.Resource, f)
		}
		fixable := f.Reason == "env_pending" || f.Reason == "route_stale"
		if (f.Fix != nil) != fixable {
			t.Errorf("%s %s: fix = %v, want offered %v", f.Resource, f.Reason, f.Fix, fixable)
		}
	}
	if again := Finalize(Runtime("web", []Pending{{Kind: "env"}}), core.Drifts()); again[0].ID != Finalize(found[:1], core.Drifts())[0].ID {
		t.Error("id must be stable for the same finding")
	}
}
