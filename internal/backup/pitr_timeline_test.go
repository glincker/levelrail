package backup

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRecoveryTimeline(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2027, 1, 1, h, 0, 0, 0, time.UTC) }
	row := func(h int, status, note string) store.PITRRestoreHistory {
		return store.PITRRestoreHistory{Status: status, Error: note, FinishedAt: at(h).Format(time.RFC3339)}
	}
	ok := store.BackupStatusSucceeded
	backup := store.BaseBackupHistory{ID: "b1", StartedAt: at(10).Format(time.RFC3339)}
	forkedEarlier := row(11, ok, "")
	forkedEarlier.TargetTimestamp = at(9).Format(time.RFC3339)
	forkedLater := row(14, ok, "")
	forkedLater.TargetTimestamp = at(13).Format(time.RFC3339)
	tests := []struct {
		name    string
		history []store.PITRRestoreHistory
		target  time.Time
		want    string
	}{
		{"never restored", nil, at(12), timelineLatest},
		{"target before a later restore", []store.PITRRestoreHistory{row(14, ok, "")}, at(12), timelineCurrent},
		{"target after the restore", []store.PITRRestoreHistory{row(11, ok, "")}, at(12), timelineLatest},
		{"restore older than the backup", []store.PITRRestoreHistory{row(9, ok, "")}, at(12), timelineLatest},
		{"failed restore does not fork", []store.PITRRestoreHistory{row(14, store.BackupStatusFailed, "boom")}, at(12), timelineLatest},
		{"restore into a new database does not fork", []store.PITRRestoreHistory{row(14, ok, cloneNote("x", cloneDone))}, at(12), timelineLatest},
		{"later restore forked past the target", []store.PITRRestoreHistory{row(11, ok, ""), forkedLater}, at(12), timelineLatest},
		{"backup abandoned by a restore", []store.PITRRestoreHistory{forkedEarlier}, at(12), ""},
		{"restores on both sides are refused", []store.PITRRestoreHistory{row(11, ok, ""), row(14, ok, "")}, at(12), ""},
	}
	for _, tc := range tests {
		got, err := recoveryTimeline(tc.history, backup, tc.target)
		if got != tc.want || (tc.want == "") != (err != nil) {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
		if err != nil && !strings.Contains(err.Error(), "taken after 2027-01-01T11:00:00Z") {
			t.Errorf("%s: refusal does not say what to do: %v", tc.name, err)
		}
	}
}
