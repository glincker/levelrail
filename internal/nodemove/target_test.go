package nodemove

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func startDatabaseMove(t *testing.T, s Store, exec Executor, c *clock) (*Runner, store.NodeMove) {
	t.Helper()
	r := newRunner(s, exec, c)
	m, err := r.Start(context.Background(), Request{Kind: "database", Resource: "main", FromNodeID: "a", ToNodeID: "b", Volumes: []string{"v"}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return r, m
}

func TestRollbackCleansTheTargetOnceTheSourceRuns(t *testing.T) {
	back := "preflight main|stop main@a|copy v a>b|place main@b|resume main|stop main@b|place main@a|resume main|remove main@b"
	tests := []struct {
		name       string
		sourceDown int
		wantOps    string
		wantErr    string
	}{
		{"a container started late is removed, then the new volume", 3, back + "|rmvol v@b", ""},
		{"volumes stay when the source never runs", 1000, back, "volumes kept on the target"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, f := openStore(t), newFakeExec()
			f.readyAt["database/main"] = -1
			f.missing, f.late, f.sourceDown = []string{"v"}, []string{"late"}, tt.sourceDown
			c := &clock{t: time.Unix(1_700_000_000, 0)}
			r, m := startDatabaseMove(t, s, f, c)
			got := runUntilDone(t, r, s, m.ID, c)
			if got.Status != store.NodeMoveStatusRolledBack || !strings.Contains(got.Error, tt.wantErr) {
				t.Fatalf("status %s, error %q, want rolled_back with %q", got.Status, got.Error, tt.wantErr)
			}
			if ops := strings.Join(f.ops(), "|"); ops != tt.wantOps {
				t.Fatalf("ops  %s\nwant %s", ops, tt.wantOps)
			}
			if len(f.onTarget) != 0 {
				t.Fatalf("containers left on the target: %v", f.onTarget)
			}
		})
	}
}

// asideFake is a logical move onto a target that still holds earlier data.
type asideFake struct {
	*logicalFake
	retention time.Duration
	refuse    error
}

func (f *asideFake) SetAside(_ context.Context, m store.NodeMove) (string, error) {
	if len(f.onTarget) > 0 {
		return "", errors.New("copied under a running container")
	}
	f.log("aside")
	return "v-premove-" + m.ID, nil
}

func (f *asideFake) WipeTarget(context.Context, store.NodeMove) error {
	if len(f.onTarget) > 0 {
		return errors.New("wiped under a running container")
	}
	f.log("wipe")
	return nil
}

func (f *asideFake) SafetyCopyRetention(context.Context) time.Duration { return f.retention }

func (f *asideFake) RemoveSafetyCopy(_ context.Context, _ store.NodeMove, v string) error {
	if f.refuse == nil {
		f.log("expire " + v)
	}
	return f.refuse
}

func TestMoveBackRemovesTheLeftoverContainerBeforeTheVolumeIsTouched(t *testing.T) {
	f := &asideFake{logicalFake: &logicalFake{fakeExec: newFakeExec()}}
	f.onTarget = []string{"old"}
	c := &clock{t: time.Unix(1_700_000_000, 0)}
	db := openStore(t)
	r, m := startDatabaseMove(t, db, f, c)
	got := runUntilDone(t, r, db, m.ID, c)
	if got.Status != store.NodeMoveStatusSucceeded {
		t.Fatalf("status %s: %s", got.Status, got.Error)
	}
	if trace := strings.Join(f.trace, "|"); strings.Count(trace, "aside") != 1 || strings.Index(trace, "aside") > strings.Index(trace, "wipe") {
		t.Fatalf("trace = %s, want one safety copy before the wipe", trace)
	}
	if strings.Join(f.stale, ",") != "old" {
		t.Fatalf("verify was told to ignore %v, want the leftover container", f.stale)
	}
	if SafetyCopy(got) != "v-premove-"+m.ID {
		t.Fatalf("safety copy = %q, want it listed on the move", SafetyCopy(got))
	}
}

func TestSafetyCopiesAreKeptUntilTheRetentionSetting(t *testing.T) {
	const copyName = "v-premove-mv_1"
	tests := []struct {
		name      string
		retention time.Duration
		age       time.Duration
		refuse    error
		wantKept  bool
	}{
		{"no retention keeps it", 0, 1000 * time.Hour, nil, true},
		{"young copy stays", 48 * time.Hour, 47 * time.Hour, nil, true},
		{"unconfirmed live data keeps it", 48 * time.Hour, 49 * time.Hour, errors.New("not running"), true},
		{"expired copy goes and is recorded", 48 * time.Hour, 49 * time.Hour, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &asideFake{logicalFake: &logicalFake{fakeExec: newFakeExec()}, retention: tt.retention, refuse: tt.refuse}
			c := &clock{t: time.Unix(1_700_000_000, 0)}
			db := openStore(t)
			r, m := startDatabaseMove(t, db, f, c)
			runUntilDone(t, r, db, m.ID, c)
			c.t = c.t.Add(tt.age)
			r.Tick(context.Background())
			got, err := db.GetNodeMove(context.Background(), m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if kept := SafetyCopy(got) == copyName; kept != tt.wantKept {
				t.Fatalf("kept = %v, want %v (trace %v)", kept, tt.wantKept, f.trace)
			}
		})
	}
}

func TestHistoryTrimKeepsSavedState(t *testing.T) {
	r := &Runner{now: time.Now}
	m := store.NodeMove{}
	for range keepSteps {
		r.record(&m, PhasePreflight, OutcomeRetry, "try")
	}
	r.record(&m, PhaseCopyVolumes, OutcomeWaiting, keptPrefix+"copy")
	for range maxSteps * 2 {
		r.record(&m, PhaseVerify, OutcomeWaiting, "probe")
	}
	if len(m.Steps) != maxSteps || SafetyCopy(m) != "copy" {
		t.Fatalf("%d steps, safety copy %q", len(m.Steps), SafetyCopy(m))
	}
}
