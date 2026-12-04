package backup

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type asleepStore struct{ *skipRecordingStore }

func (asleepStore) GetDatabaseSleep(_ context.Context, name string) (store.DatabaseSleep, error) {
	return store.DatabaseSleep{Name: name, Sleeping: true}, nil
}

func TestScheduler_SkipReasonForSleepingDatabase(t *testing.T) {
	d := scheduledDB("main", "0 3 * * *", 0)
	d.Suspended = true
	fs := &skipRecordingStore{fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{d}}}
	s := NewScheduler(asleepStore{fs}, &fakeScheduledRunner{}, nil, nil)
	if !s.skipStopped(context.Background(), d) || len(fs.reasons) != 1 || fs.reasons[0] != SkipReasonDatabaseAsleep {
		t.Fatalf("reasons = %v, want one asleep skip", fs.reasons)
	}
}
