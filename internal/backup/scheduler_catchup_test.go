package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type catchUpStore struct {
	*fakeComposeScheduleStore
	base []store.DesiredDatabase
	last time.Time
}

func (c *catchUpStore) ListBaseBackupScheduledDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return c.base, nil
}

func (c *catchUpStore) LastDatabaseBackupStart(context.Context, store.DesiredDatabase) (time.Time, bool, error) {
	return c.last, !c.last.IsZero(), nil
}

func (c *catchUpStore) LastBaseBackupStart(context.Context, store.DesiredDatabase) (time.Time, bool, error) {
	return c.last, !c.last.IsZero(), nil
}

func (c *catchUpStore) LastComposeServiceBackupStart(context.Context, string, string) (time.Time, bool, error) {
	return c.last, !c.last.IsZero(), nil
}

func TestScheduler_Tick_RunsBackupsMissedDuringARestart(t *testing.T) {
	for name, tc := range map[string]struct {
		last time.Time
		want int
	}{
		"two periods ago": {time.Date(2026, 8, 13, 3, 0, 0, 0, time.UTC), 1},
		"up to date":      {time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC), 0},
		"never ran":       {time.Time{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			compose := &fakeComposeScheduleStore{
				fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{scheduledDB("main", "0 3 * * *", 0)}},
				rows:              []store.ComposeServiceBackup{{App: "shop", Service: "db", BackupSchedule: "0 3 * * *", BackupTargetID: "t", Enabled: true}},
			}
			st := &catchUpStore{fakeComposeScheduleStore: compose, last: tc.last,
				base: []store.DesiredDatabase{{Name: "pitr", BaseBackupSchedule: "0 3 * * *", BackupTargetID: "t"}}}
			dumps, bases, stacks := &fakeScheduledRunner{}, &fakeScheduledBaseBackups{}, &fakeComposeScheduledRunner{}
			s := NewScheduler(st, dumps, nil, nil)
			s.BaseBackups, s.ComposeServices = bases, stacks

			baseTick(t, s, 9)
			if n := len(dumps.calls) + len(bases.calls) + len(stacks.calls); n != 0 {
				t.Fatalf("first tick ran %d backups, want it to only arm", n)
			}
			baseTick(t, s, 10)
			baseTick(t, s, 11)
			if len(dumps.calls) != tc.want || len(bases.calls) != tc.want || len(stacks.calls) != tc.want {
				t.Fatalf("dumps %d, base %d, compose %d, want %d each", len(dumps.calls), len(bases.calls), len(stacks.calls), tc.want)
			}
		})
	}
}

func TestScheduler_Tick_ResumedScheduleDoesNotCatchUp(t *testing.T) {
	db := scheduledDB("main", "0 3 * * *", 0)
	base := store.DesiredDatabase{Name: "pitr", BaseBackupSchedule: "0 3 * * *", BackupTargetID: "t"}
	row := store.ComposeServiceBackup{App: "shop", Service: "db", BackupSchedule: "0 3 * * *", BackupTargetID: "t", Enabled: true}
	schedules := &fakeScheduleStore{}
	compose := &fakeComposeScheduleStore{fakeScheduleStore: schedules}
	st := &catchUpStore{fakeComposeScheduleStore: compose, last: time.Date(2026, 8, 13, 3, 0, 0, 0, time.UTC)}
	dumps, bases, stacks := &fakeScheduledRunner{}, &fakeScheduledBaseBackups{}, &fakeComposeScheduledRunner{}
	s := NewScheduler(st, dumps, nil, nil)
	s.BaseBackups, s.ComposeServices = bases, stacks

	baseTick(t, s, 9)
	schedules.dbs, st.base, compose.rows = []store.DesiredDatabase{db}, []store.DesiredDatabase{base}, []store.ComposeServiceBackup{row}
	baseTick(t, s, 10)
	baseTick(t, s, 11)
	if n := len(dumps.calls) + len(bases.calls) + len(stacks.calls); n != 0 {
		t.Fatalf("schedules added after boot ran %d backups at once, want them to wait for their cron time", n)
	}
}
