package fixit

import (
	"context"
	"errors"
	"testing"
)

func TestDataDeletingFixesNeedConfirmation(t *testing.T) {
	ctx := context.Background()
	ran := 0
	prune := func(context.Context) (int64, error) { ran++; return 1, nil }
	reclaim := func(context.Context) (DiskReclaim, error) { return DiskReclaim{VolumesBytes: 1}, nil }
	e := NewEngine(&memStore{})
	for _, f := range []Fix{
		DiskFix(DiskDeps{
			Free:        func(context.Context) (int64, int64, error) { return 1, 100, nil },
			Reclaimable: reclaim, Prune: prune, WarnFreePercent: 10,
		}),
		OrphansFix(OrphansDeps{
			Check:       func(context.Context) (CheckState, error) { return CheckState{Failing: true}, nil },
			Reclaimable: reclaim, Prune: prune,
		}),
	} {
		if err := e.Register(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"disk.reclaim", "docker.orphans.prune"} {
		if _, err := e.Apply(ctx, id, "root", nil); !errors.Is(err, ErrConfirmRequired) || ran != 0 {
			t.Fatalf("%s unconfirmed: err=%v ran=%d", id, err, ran)
		}
		if _, err := e.ApplyStanding(ctx, id, "system", StandingLimits{MaxTargets: 10, MaxBytes: 10}, func(View) error { return nil }); !errors.Is(err, ErrStandingRefused) {
			t.Fatalf("%s standing: err=%v", id, err)
		}
	}
	if _, err := e.ApplyConfirmed(ctx, "disk.reclaim", "root", nil); err != nil || ran != 1 {
		t.Fatalf("confirmed: err=%v ran=%d", err, ran)
	}
}
