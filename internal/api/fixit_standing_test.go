package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

// A fix that leaves its check failing runs once, then stays stopped.
func TestFixitStandingStopsAfterFailedRecheck(t *testing.T) {
	ctx := context.Background()
	rt, db := newFixitRouter(t)
	runs := 0
	rt.fixit.once.Do(func() {
		rt.fixit.engine = fixit.NewEngine(fixitAttemptStore{db})
	})
	if err := rt.fixit.engine.Register(fixit.Fix{
		ID: "test.fix", CheckID: "c", Kind: fixit.KindAuto, Risk: fixit.RiskSafe,
		Detect: func(context.Context) (fixit.Applicability, error) {
			return fixit.Applicability{Failing: true, Detail: "still bad", Changes: []fixit.Change{{Label: "x"}}}, nil
		},
		Run: func(context.Context, fixit.Input) error { runs++; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if err := rt.fixitStandingTick(ctx, time.Now()); err != nil || runs != 0 {
		t.Fatalf("ran without approval: runs %d err %v", runs, err)
	}
	if err := db.SetFixitStandingEnabled(ctx, "test.fix", true, "root", time.Now()); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := rt.fixitStandingTick(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	row, err := db.GetFixitStanding(ctx, "test.fix")
	if err != nil {
		t.Fatal(err)
	}
	if runs != 1 || row.Status != store.FixitStandingStopped || row.Message != "still bad" {
		t.Errorf("runs %d row %+v", runs, row)
	}
}
