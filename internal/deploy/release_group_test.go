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
	got := RunGroup(context.Background(), f, steps, func([]GroupStep) error { return nil })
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

func TestBuildGroupStopsBeforeRolloutOnAFailedBuild(t *testing.T) {
	steps := []GroupStep{{App: "api", Ref: "v1"}, {App: "web", Image: "w:2", Status: GroupPending}, {App: "job", Ref: "v1"}, {App: "cron", Ref: "v1"}}
	var built []string
	got := BuildGroup(context.Background(), func(_ context.Context, s *GroupStep) error {
		built = append(built, s.App)
		if s.App == "job" {
			return errors.New("compile error")
		}
		return nil
	}, steps, func([]GroupStep) error { return nil })
	want := []string{GroupBuilt, GroupSkipped, GroupFailed, GroupSkipped}
	for i, s := range steps {
		if s.Status != want[i] {
			t.Fatalf("step %s = %s, want %s", s.App, s.Status, want[i])
		}
	}
	if got != GroupRunFailed || len(built) != 2 {
		t.Fatalf("run = %s, built = %v", got, built)
	}
}

func TestRunGroupDeploysNothingItCouldNotRecord(t *testing.T) {
	f := &fakeGroup{}
	steps := []GroupStep{{App: "api", Previous: "a1"}, {App: "web", Previous: "b1"}}
	saves := 0
	got := RunGroup(context.Background(), f, steps, func([]GroupStep) error {
		if saves++; saves > 2 {
			return errors.New("disk full")
		}
		return nil
	})
	if got != GroupRunRolledBack || steps[0].Deployed == "" || steps[1].Deployed != "" {
		t.Fatalf("run = %s, steps = %+v, want web untouched and api restored", got, steps)
	}
	if want := []string{"web=b1", "api=a1"}; !slices.Equal(f.restored, want) {
		t.Errorf("restored = %v, want %v", f.restored, want)
	}
}
