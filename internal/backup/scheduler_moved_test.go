package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestForgetMovedDropsOnlyAPendingRunStillAhead(t *testing.T) {
	now := time.Date(2026, 8, 15, 4, 0, 0, 0, time.UTC)
	s := &Scheduler{Now: func() time.Time { return now }}
	for name, tc := range map[string]struct {
		pending time.Time
		kept    bool
	}{
		"ahead":       {now.Add(time.Hour), false},
		"due waiting": {now.Add(-time.Hour), true},
	} {
		m := map[string]time.Time{}
		s.forgetMoved(m, scheduleDatabase, name, "0 3 * * *")
		m[name] = tc.pending
		s.forgetMoved(m, scheduleDatabase, name, "0 3 * * *")
		if _, ok := m[name]; !ok {
			t.Fatalf("%s: an unchanged schedule lost its run", name)
		}
		s.forgetMoved(m, scheduleDatabase, name, "0 5 * * *")
		if _, ok := m[name]; ok != tc.kept {
			t.Fatalf("%s: kept = %v", name, ok)
		}
	}
}

func TestScheduler_Tick_MovedScheduleKeepsADueWaitingRun(t *testing.T) {
	volume := store.ServiceVolumeBackupConfig{ServiceName: "web", VolumeName: "data", BackupSchedule: "0 3 * * *", BackupTargetID: "t"}
	compose := &fakeComposeScheduleStore{
		fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{scheduledDB("main", "0 3 * * *", 0)},
			volumes: []store.ServiceVolumeBackupConfig{volume}, resolveVolumeName: map[string]string{"web/data": "web-data"}},
		rows: []store.ComposeServiceBackup{{App: "shop", Service: "db", BackupSchedule: "0 3 * * *", BackupTargetID: "t", Enabled: true}},
	}
	dumps, stacks := &fakeScheduledRunner{}, &fakeComposeScheduledRunner{}
	s := NewScheduler(compose, dumps, nil, nil)
	s.ComposeServices = stacks
	open := false
	s.RunWindow = func(context.Context) string {
		if open {
			return ""
		}
		// A window no tick below falls in.
		return "22:00-23:00"
	}

	baseTick(t, s, 1)
	baseTick(t, s, 4)
	compose.dbs[0].BackupSchedule, compose.volumes[0].BackupSchedule, compose.rows[0].BackupSchedule = "0 6 * * *", "0 6 * * *", "0 6 * * *"
	baseTick(t, s, 4)
	open = true
	baseTick(t, s, 5)
	if len(dumps.calls) != 1 || len(dumps.volumeCalls) != 1 || len(stacks.calls) != 1 {
		t.Fatalf("waiting run lost: dumps %d, volumes %d, compose %d", len(dumps.calls), len(dumps.volumeCalls), len(stacks.calls))
	}
}

type statusStore struct {
	*catchUpStore
	status string
}

func (c *statusStore) LastDatabaseBackupStatus(context.Context, string) (string, error) {
	return c.status, nil
}

func TestScheduler_Tick_CatchUpSkipsOnlyAfterARecentSuccess(t *testing.T) {
	for status, want := range map[string]int{store.BackupStatusSucceeded: 0, store.BackupStatusFailed: 1, "": 1} {
		// Last ran at 03:00, then moved to 05:00 and the control plane restarted after that.
		schedules := &fakeComposeScheduleStore{fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{scheduledDB("main", "0 5 * * *", 0)}}}
		st := &statusStore{catchUpStore: &catchUpStore{fakeComposeScheduleStore: schedules, last: time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC)}, status: status}
		dumps := &fakeScheduledRunner{}
		s := NewScheduler(st, dumps, nil, nil)
		s.CatchUpMinGap = func(context.Context) time.Duration { return 12 * time.Hour }
		baseTick(t, s, 6)
		baseTick(t, s, 7)
		if len(dumps.calls) != want {
			t.Errorf("last run %q: %d runs, want %d", status, len(dumps.calls), want)
		}
	}
}
