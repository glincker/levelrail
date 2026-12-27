package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDrillScheduler_InterruptedBackupsSettleAfterRestart(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	booted := e.started.Add(time.Hour)
	row := func(id string, at time.Time) {
		e.hist.rows[id] = store.BackupHistory{ID: id, Status: store.BackupStatusRunning, TargetID: "bkt_test", ObjectKey: "volumes/none", StartedAt: at.Format(time.RFC3339)}
	}
	row("bkh_before", booted.Add(-time.Minute))
	row("bkh_after", booted.Add(time.Minute))

	s := &DrillScheduler{Store: e.hist, Secrets: newTestSecrets(), Prober: e.objs, Downloader: e.objs, StaleAfter: 6 * time.Hour, BootedAt: booted, Now: func() time.Time { return booted.Add(2 * time.Minute) }}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.hist.rows["bkh_before"]; r.Status != store.BackupStatusFailed {
		t.Fatalf("a run started before boot was not settled: %+v", r)
	}
	if r := e.hist.rows["bkh_after"]; r.Status != store.BackupStatusRunning {
		t.Fatalf("a run started after boot was touched: %+v", r)
	}
}

func TestDrillScheduler_SweepSkipsRunsThisProcessOwns(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	booted := e.started.Add(time.Hour)
	// The clock stepped back after boot, so a live run looks older than boot.
	e.hist.rows["bkh_live"] = store.BackupHistory{ID: "bkh_live", Status: store.BackupStatusRunning, TargetID: "bkt_test", ObjectKey: "volumes/none", StartedAt: booted.Add(-time.Minute).Format(time.RFC3339)}
	cancels := &RunCancels{}
	_, run := cancels.begin(context.Background(), store.RunKindBackup, "bkh_live")

	s := &DrillScheduler{Store: e.hist, Secrets: newTestSecrets(), Runner: &DrillRunner{Cancels: cancels}, Prober: e.objs, Downloader: e.objs, BootedAt: booted, Now: func() time.Time { return booted.Add(time.Minute) }}
	if err := s.sweepInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.hist.rows["bkh_live"]; r.Status != store.BackupStatusRunning {
		t.Fatalf("a live run was settled: %+v", r)
	}
	run.end()
	if err := s.sweepInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.hist.rows["bkh_live"]; r.Status != store.BackupStatusFailed {
		t.Fatalf("an ownerless run was not settled: %+v", r)
	}
}

func TestDrillScheduler_SweepCancelsHungOwnedRun(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	e.hist.rows["bkh_hung"] = store.BackupHistory{ID: "bkh_hung", Status: store.BackupStatusRunning, TargetID: "bkt_test", ObjectKey: "volumes/none", StartedAt: e.started.Format(time.RFC3339)}
	cancels := &RunCancels{}
	ctx, run := cancels.begin(context.Background(), store.RunKindBackup, "bkh_hung")

	s := &DrillScheduler{Store: e.hist, Secrets: newTestSecrets(), Runner: &DrillRunner{Cancels: cancels}, Prober: e.objs, Downloader: e.objs, StaleAfter: time.Hour, Now: func() time.Time { return e.started.Add(2 * time.Hour) }}
	if err := s.sweepInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("a run past StaleAfter was not canceled")
	}
	run.end()
	if err := s.sweepInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.hist.rows["bkh_hung"]; r.Status != store.BackupStatusFailed {
		t.Fatalf("the canceled run was not settled: %+v", r)
	}
}
