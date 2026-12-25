package backup

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type suspendableComposeStore struct {
	*fakeComposeScheduleStore
	suspended bool
}

func (s *suspendableComposeStore) GetDesiredService(_ context.Context, name string) (*store.DesiredService, error) {
	return &store.DesiredService{Name: name, Suspended: s.suspended && name == "shop-db"}, nil
}

func TestScheduler_Tick_SkipsStoppedComposeService(t *testing.T) {
	row := store.ComposeServiceBackup{App: "shop", Service: "db", BackupTargetID: "t", BackupSchedule: "0 * * * *", Enabled: true}
	st := &suspendableComposeStore{fakeComposeScheduleStore: &fakeComposeScheduleStore{fakeScheduleStore: &fakeScheduleStore{}, rows: []store.ComposeServiceBackup{row}}, suspended: true}
	run := &fakeComposeScheduledRunner{}
	s := NewScheduler(st, &fakeScheduledRunner{}, nil, nil)
	s.ComposeServices = run

	baseTick(t, s, 1)
	baseTick(t, s, 2)
	if len(run.calls) != 0 {
		t.Fatalf("stopped service was backed up: %v", run.calls)
	}
	st.suspended = false
	baseTick(t, s, 3)
	if len(run.calls) != 1 {
		t.Fatalf("calls after start = %v, want one", run.calls)
	}
}
