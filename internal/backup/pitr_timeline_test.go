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
	forked := func(h int, state string) store.PITRRestoreHistory {
		return store.PITRRestoreHistory{Status: store.BackupStatusFailed, ForkState: state, ForkedAt: at(h).Format(time.RFC3339)}
	}
	kept, undone := store.PITRForkKept, store.PITRForkUndone
	from := func(h int, r store.PITRRestoreHistory) store.PITRRestoreHistory {
		r.StartedAt = at(h).Format(time.RFC3339)
		return r
	}
	whileRestoring := "before 2027-01-01T11:00:00Z or after 2027-01-01T14:00:00Z"
	own := store.PITRRestoreHistory{ID: "own", Status: store.BackupStatusRunning}
	unsettled := "is not settled yet"
	tests := []struct {
		name    string
		history []store.PITRRestoreHistory
		target  time.Time
		want    string
		says    string
	}{
		{"never restored", nil, at(12), timelineLatest, ""},
		{"target before a later restore", []store.PITRRestoreHistory{row(14, ok, "")}, at(12), timelineCurrent, ""},
		{"target after the restore", []store.PITRRestoreHistory{row(11, ok, "")}, at(12), timelineLatest, ""},
		{"restore older than the backup", []store.PITRRestoreHistory{row(9, ok, "")}, at(12), timelineLatest, ""},
		{"failed restore does not fork", []store.PITRRestoreHistory{row(14, store.BackupStatusFailed, "boom")}, at(12), timelineLatest, ""},
		{"restore into a new database does not fork", []store.PITRRestoreHistory{row(14, ok, cloneNote("x", cloneDone))}, at(12), timelineLatest, ""},
		{"later restore forked past the target", []store.PITRRestoreHistory{row(11, ok, ""), forkedLater}, at(12), timelineLatest, ""},
		{"backup abandoned by a restore", []store.PITRRestoreHistory{forkedEarlier}, at(12), "", ""},
		{"restores on both sides are refused", []store.PITRRestoreHistory{row(11, ok, ""), row(14, ok, "")}, at(12), "", ""},
		{"promoted but reported as failed, target before it", []store.PITRRestoreHistory{forked(14, kept)}, at(12), timelineCurrent, ""},
		{"promoted but reported as failed, target after it", []store.PITRRestoreHistory{forked(11, kept)}, at(12), timelineLatest, ""},
		{"rolled back attempt", []store.PITRRestoreHistory{forked(11, undone)}, at(12), timelineCurrent, ""},
		{"rolled back before the backup", []store.PITRRestoreHistory{forked(9, undone)}, at(12), timelineCurrent, ""},
		{"rolled back, then a restore promoted", []store.PITRRestoreHistory{forked(9, undone), row(11, ok, "")}, at(12), timelineLatest, ""},
		{"promoted, then a later one rolled back", []store.PITRRestoreHistory{row(11, ok, ""), forked(13, undone)}, at(12), "", ""},
		{"promoted before the backup, then one rolled back", []store.PITRRestoreHistory{row(8, ok, ""), forked(11, undone)}, at(12), timelineCurrent, ""},
		{"cut off and not settled", []store.PITRRestoreHistory{forked(14, store.PITRForkOpen)}, at(12), "", unsettled},
		{"another restore still runs", []store.PITRRestoreHistory{{ID: "other", Status: store.BackupStatusRunning}}, at(12), "", unsettled},
		{"rolled back at an unknown time", []store.PITRRestoreHistory{{ForkState: undone}}, at(12), "", "rolled back"},
		{"target while a restore ran", []store.PITRRestoreHistory{from(11, row(14, ok, ""))}, at(12), "", whileRestoring},
		{"target when a restore started", []store.PITRRestoreHistory{from(11, forked(14, kept))}, at(11), "", whileRestoring},
		{"target when a restore was done", []store.PITRRestoreHistory{from(11, row(14, ok, ""))}, at(14), timelineLatest, ""},
		{"target before a restore started", []store.PITRRestoreHistory{from(13, row(14, ok, ""))}, at(12), timelineCurrent, ""},
		{"target while a clone ran", []store.PITRRestoreHistory{from(11, row(14, ok, cloneNote("x", cloneDone)))}, at(12), timelineLatest, ""},
		{"target while a failed restore ran", []store.PITRRestoreHistory{from(11, row(14, store.BackupStatusFailed, "boom"))}, at(12), timelineLatest, ""},
		{"the attempt itself", []store.PITRRestoreHistory{own}, at(12), timelineLatest, ""},
	}
	for _, tc := range tests {
		got, err := recoveryTimeline(tc.history, "own", backup, tc.target)
		if got != tc.want || (tc.want == "") != (err != nil) {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
		if tc.says == "" {
			tc.says = "taken after 2027-01-01T11:00:00Z"
		}
		if err != nil && !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: refusal does not say what to do: %v", tc.name, err)
		}
	}
}
