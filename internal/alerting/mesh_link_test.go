package alerting

import (
	"context"
	"testing"
	"time"
)

type fakeMeshLinks struct {
	down  []string
	known bool
}

func (f *fakeMeshLinks) DownMeshLinks(context.Context) ([]string, bool, error) {
	return f.down, f.known, nil
}

func TestMeshLinkHoldResolveAndMeshOff(t *testing.T) {
	src := &fakeMeshLinks{known: true}
	tr := &meshLinkTracker{}
	r := Rule{ID: "m", Kind: KindMeshLinkDown}
	now := time.Unix(1000, 0)
	step := func(after time.Duration, down ...string) string {
		t.Helper()
		src.down = down
		now = now.Add(after)
		next, notice, err := evaluateMeshLink(context.Background(), src, tr, r, time.Minute, now)
		if err != nil {
			t.Fatal(err)
		}
		r = next
		return notice
	}

	step(0, "a to b")
	step(30*time.Second, "a to c")
	step(45*time.Second, "a to b")
	if r.Firing {
		t.Fatal("outages shorter than the hold time must not add up")
	}
	if notice := step(time.Minute, "a to b"); !r.Firing || notice != "a to b" {
		t.Fatalf("want firing for a to b, got firing=%v notice=%q", r.Firing, notice)
	}
	src.known = false
	step(time.Minute)
	if !r.Firing {
		t.Fatal("an unreadable mesh must keep the state")
	}
	src.known = true
	step(time.Minute)
	if r.Firing {
		t.Fatal("want resolved once no link is down")
	}
	// Mesh off reports a known, empty link set.
	step(time.Hour)
	if r.Firing {
		t.Fatal("must not fire with mesh off")
	}
}
