package dokployextras

import (
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
)

func TestPlanBackupsChosenTarget(t *testing.T) {
	disc := &platformimport.Discovery{Platform: platformimport.Coolify, Databases: []platformimport.Database{
		{Name: "shop-db", Backups: []platformimport.BackupSchedule{{Schedule: "0 3 * * *", Enabled: true, Remote: true}}},
		{Name: "logs-db", Backups: []platformimport.BackupSchedule{{Schedule: "0 4 * * *"}}},
	}}
	chosen := &ChosenTarget{ID: "bkt_1", Name: "primary"}
	tests := []struct {
		name       string
		opts       BackupOptions
		wantState  string
		wantPaused bool
	}{
		{"no target keeps the review", BackupOptions{Limit: 10}, StateReview, true},
		{"chosen, paused by default", BackupOptions{Limit: 10, Chosen: chosen}, StateWouldCreate, true},
		{"chosen, enabled", BackupOptions{Limit: 10, Chosen: chosen, EnableSchedules: true}, StateWouldCreate, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := PlanBackups(disc, tc.opts).Schedules
			if len(got) != 2 || got[0].State != tc.wantState || got[0].Paused != tc.wantPaused || !got[1].Paused {
				t.Fatalf("schedules = %+v", got)
			}
			if tc.opts.Chosen != nil && (got[0].TargetID != "bkt_1" || got[0].Target != "primary") {
				t.Fatalf("target = %+v", got[0])
			}
		})
	}
}

func TestLimitToCreated(t *testing.T) {
	imp := &BackupImport{Schedules: []BackupSchedule{
		{SourceID: "a", Database: "shop-db", State: StateWouldCreate},
		{SourceID: "b", Database: "old-db", State: StateWouldCreate},
	}}
	imp.LimitToCreated(map[string]string{"a": "shop-db-2"}, noJournal{})
	got := imp.Schedules
	if got[0].Database != "shop-db-2" || got[0].State != StateWouldCreate || got[1].State != StateSkipped {
		t.Fatalf("schedules = %+v", got)
	}
}

type noJournal struct{}

func (noJournal) FindCreated(string, string) (Record, bool) { return Record{}, false }
func (noJournal) Created(Record)                            {}
func (noJournal) Resumed(Record)                            {}
func (noJournal) Failed(string, string)                     {}
