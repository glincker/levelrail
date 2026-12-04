package scheduledtask

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestChain_ClaimIsOnceAndCycleRejected(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir()+"/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "x", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE desired_services SET exec_enabled = 0`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: id, ServiceName: "web", Name: id, Command: []string{"x"}, Schedule: "@daily", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetScheduledTaskChain(ctx, "b", "a"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetScheduledTaskChain(ctx, "a", "b"); err == nil {
		t.Fatal("cycle accepted")
	}
	r := &Runner{Apps: db, Runs: db, History: db}
	// Exec is off for the app, so the follower is recorded as refused without a runtime.
	r.fireFollowers(ctx, store.ScheduledTask{ID: "a", ServiceName: "web"}, "jr_up")
	r.fireFollowers(ctx, store.ScheduledTask{ID: "a", ServiceName: "web"}, "jr_up")
	runs, err := db.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: "web", TaskID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Trigger != store.ScheduledTaskTriggerChain || runs[0].Status != store.ScheduledTaskStatusFailed {
		t.Fatalf("runs = %+v, want one refused chain run", runs)
	}
	if ok, err := db.ClaimScheduledTaskChainFire(ctx, "b", "jr_up", time.Now()); err != nil || ok {
		t.Fatalf("second claim = %v, %v", ok, err)
	}
}
