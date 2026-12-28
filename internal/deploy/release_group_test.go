package deploy

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type fakeGroup struct {
	bad      string
	restored []string
}

func (f *fakeGroup) Deploy(_ context.Context, s GroupStep) (string, error) {
	if s.App == f.bad {
		return s.App + "-new", errors.New("unhealthy")
	}
	return s.App + "-new", nil
}

func (f *fakeGroup) Restore(_ context.Context, s GroupStep) error {
	f.restored = append(f.restored, s.App+"="+s.Previous)
	return nil
}

func TestRunGroupStopsAndRestores(t *testing.T) {
	f := &fakeGroup{bad: "worker"}
	steps := []GroupStep{{App: "api", Previous: "a1"}, {App: "worker", Previous: "w1"}, {App: "web", Previous: "b1"}}
	got := RunGroup(context.Background(), f, steps, func([]GroupStep) {})
	if got != GroupRunRolledBack {
		t.Fatalf("result = %s", got)
	}
	if want := []string{"worker=w1", "api=a1"}; !slices.Equal(f.restored, want) {
		t.Errorf("restored = %v, want %v", f.restored, want)
	}
	if steps[1].Deployed != "worker-new" {
		t.Errorf("the failed step did not record what it saved: %q", steps[1].Deployed)
	}
	if steps[2].Status != GroupSkipped {
		t.Errorf("web status = %s", steps[2].Status)
	}
}
