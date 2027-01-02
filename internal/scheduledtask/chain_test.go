package scheduledtask

import (
	"context"
	"errors"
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

type failingApps struct{}

func (failingApps) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("database is locked")
}

func TestChain_AppLoadFailureIsRecordedAsFailedRun(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, t.TempDir()+"/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "x", Port: 80}); err != nil {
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
	r := &Runner{
		Apps: failingApps{}, Runs: db, History: &busyHistory{DB: db}, Limits: DefaultLimits(),
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
	r.fireFollowers(ctx, store.ScheduledTask{ID: "a", ServiceName: "web"}, "jr_up")
	runs, err := db.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: "web", TaskID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Trigger != store.ScheduledTaskTriggerChain || runs[0].Status != store.ScheduledTaskStatusFailed {
		t.Fatalf("runs = %+v, want one failed chain run", runs)
	}
}

func TestChain_ShutdownEndsRetryWaitAndStillRecords(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, t.TempDir()+"/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "x", Port: 80}); err != nil {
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
	stop, shutdown := context.WithCancel(ctx)
	defer shutdown()
	waits := 0
	r := &Runner{
		Apps: failingApps{}, Runs: db, History: db, Limits: DefaultLimits(), Shutdown: stop,
		Sleep: func(ctx context.Context, _ time.Duration) error {
			waits++
			shutdown()
			<-ctx.Done()
			return ctx.Err()
		},
	}
	r.fireFollowers(ctx, store.ScheduledTask{ID: "a", ServiceName: "web"}, "jr_up")
	runs, err := db.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: "web", TaskID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if waits != 1 || len(runs) != 1 || runs[0].Status != store.ScheduledTaskStatusFailed {
		t.Fatalf("waits = %d, runs = %+v, want one wait and one failed run", waits, runs)
	}
}

// busyHistory refuses the first run insert; the chain methods come from the DB.
type busyHistory struct {
	*store.DB
	failed bool
}

func (h *busyHistory) CreateScheduledTaskRun(ctx context.Context, row store.ScheduledTaskRun) error {
	if !h.failed {
		h.failed = true
		return errors.New("database is locked")
	}
	return h.DB.CreateScheduledTaskRun(ctx, row)
}
