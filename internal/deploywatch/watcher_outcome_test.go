package deploywatch

import (
	"context"
	"slices"
	"testing"
)

func TestWatcher_RollbackReportsOutcomes(t *testing.T) {
	f := newWatchFixture(t, true)
	var got []string
	f.watcher.Outcome = func(_ context.Context, app, attemptID, targetID, _ string) {
		got = append(got, app+"/"+attemptID+"/"+targetID)
	}
	f.watcher.Restarts = fakeRestarts(10)
	f.watcher.Tick(context.Background())
	f.watcher.Tick(context.Background())

	want := []string{"web/dep_v2/", "web/dep_v2/dep_v1"}
	if !slices.Equal(got, want) {
		t.Errorf("Rollback outcomes = %v, want %v", got, want)
	}
}
