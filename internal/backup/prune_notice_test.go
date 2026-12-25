package backup

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type memPruneAudit struct{ entries []store.AuditEntry }

func (m *memPruneAudit) SaveAuditEntry(_ context.Context, e store.AuditEntry) error {
	m.entries = append(m.entries, e)
	return nil
}

func TestScheduler_RecordsOnlyLargePrunes(t *testing.T) {
	ctx := context.Background()
	database := store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, BackupTargetID: "t1", BackupRetain: 5}
	runDB := func(s *Scheduler) error { return s.runScheduled(ctx, database) }
	runVolume := func(s *Scheduler) error { return s.runScheduledVolume(ctx, scheduledVolume(5)) }
	for _, tc := range []struct {
		name    string
		removed int
		run     func(*Scheduler) error
		want    *PruneNotice
	}{
		{"database above", 3, runDB, &PruneNotice{Database: "pg", Count: 3, Keep: 5}},
		{"database at the limit", 2, runDB, nil},
		{"volume above", 3, runVolume, &PruneNotice{App: "web", Volume: "data", Count: 3, Keep: 5}},
		{"volume at the limit", 2, runVolume, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pruned := make([]store.PrunedBackup, tc.removed)
			audit := &memPruneAudit{}
			s := &Scheduler{
				Store: &fakeScheduleStore{pruneReturn: pruned, volumePruneReturn: pruned}, Runner: &fakeScheduledRunner{},
				PruneAudit: audit, PruneNoticeAbove: func(context.Context) int { return 2 },
			}
			if err := tc.run(s); err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if len(audit.entries) != 0 {
					t.Fatalf("entries = %+v, want none", audit.entries)
				}
				return
			}
			if len(audit.entries) != 1 || audit.entries[0].Action != AuditActionRetentionRemoved {
				t.Fatalf("entries = %+v, want one", audit.entries)
			}
			var got PruneNotice
			if err := json.Unmarshal([]byte(audit.entries[0].Detail), &got); err != nil || got != *tc.want {
				t.Fatalf("notice = %+v, %v, want %+v", got, err, *tc.want)
			}
		})
	}
}

func TestScheduler_TieredPruneReportsWhatItRemoved(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{RetainDaily: 1}
	e.hist.refuse = map[string]error{"b1": store.ErrBackupPinned}
	for i, id := range []string{"b0", "b1", "b2", "b3"} {
		at := e.started.AddDate(0, 0, -i).Format("2006-01-02T15:04:05Z07:00")
		e.hist.rows[id] = store.BackupHistory{ID: id, Status: store.BackupStatusSucceeded, ServiceName: "web", VolumeName: "data", TargetID: "bkt_test", ObjectKey: id, StartedAt: at}
	}
	s := &Scheduler{Runner: e.runner, Deleter: e.objs, Policies: e.hist, GFS: e.hist}
	got := s.pruneGFS(context.Background(), store.ServiceVolumeBackupConfig{ServiceName: "web", VolumeName: "data"})
	if want := (PruneNotice{Count: 2, Daily: 1}); got != want {
		t.Fatalf("notice = %+v, want %+v", got, want)
	}
}
