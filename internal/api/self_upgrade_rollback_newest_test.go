package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

// Only the newest attempt may be rolled back, and only to the point it took itself.
func TestSelfUpgradeRollbackOnlyNewestAttemptWithItsOwnPoint(t *testing.T) {
	rt, cookie, _ := newSelfUpgradeRouter(t, true, nil)
	var restored []string
	rt.selfUpgrade.restore = func(_ context.Context, args []string) error {
		restored = args
		return nil
	}
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	points := selfupgrade.NewRestorePoints(rt.dataDir)
	j := selfupgrade.NewJournal(rt.dataDir)
	start := time.Now().Add(-time.Hour)
	save := func(id string, at time.Time, ownPoint bool) {
		t.Helper()
		if ownPoint {
			if _, err := points.Create(selfupgrade.RestorePoint{ID: "rp-" + id, AttemptID: id, Version: "v1.0.0", CreatedAt: at}, file, file, ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := j.Save(selfupgrade.Attempt{
			ID: id, FromVersion: "v1.0.0", ToVersion: "v1.1.0", Outcome: selfupgrade.OutcomeFailed,
			FailedStep: selfupgrade.StepHealth, Error: "boom", StartedAt: at, FinishedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	rollback := func(id string) (int, string) {
		code, body := suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+id+"/rollback", "")
		return code, string(body)
	}
	save("su-old", start, true)
	save("su-new", start.Add(time.Minute), true)
	if code, body := rollback("su-old"); code != http.StatusConflict || !strings.Contains(body, "newer upgrade attempt") || restored != nil {
		t.Fatalf("older attempt = %d %s", code, body)
	}
	if code, body := rollback("su-new"); code != http.StatusAccepted || !slices.Contains(restored, "rp-su-new") {
		t.Fatalf("newest attempt = %d %s, args %v", code, body, restored)
	}
	restored = nil
	save("su-bare", start.Add(2*time.Minute), false)
	if code, body := rollback("su-bare"); code != http.StatusConflict || restored != nil {
		t.Fatalf("attempt without its own point = %d %s", code, body)
	}
}

type brokenUpgradeHistory struct{ UpgradeHistoryStore }

func (brokenUpgradeHistory) ListUpgradeHistory(context.Context, int) ([]store.UpgradeHistoryEntry, error) {
	return nil, errors.New("locked")
}

// An installer upgrade records no attempt, so the history row has to block the older rollback.
func TestSelfUpgradeRollbackRefusedAfterALaterVersionChange(t *testing.T) {
	finished := time.Now().Add(-time.Hour)
	for name, tt := range map[string]struct {
		entry  *store.UpgradeHistoryEntry
		broken bool
		want   int
	}{
		"nothing since":            {want: http.StatusAccepted},
		"before it finished":       {entry: &store.UpgradeHistoryEntry{ToVersion: "v1.2.0", OccurredAt: finished.Add(-time.Minute)}, want: http.StatusAccepted},
		"old release back late":    {entry: &store.UpgradeHistoryEntry{ToVersion: "v1.0.0", OccurredAt: finished.Add(time.Minute)}, want: http.StatusAccepted},
		"own new release late":     {entry: &store.UpgradeHistoryEntry{ToVersion: "v1.1.0", Method: upgradehistory.MethodSelfUpgrade, OccurredAt: finished.Add(time.Minute)}, want: http.StatusAccepted},
		"installer, same target":   {entry: &store.UpgradeHistoryEntry{ToVersion: "v1.1.0", Method: upgradehistory.MethodInstallScript, OccurredAt: finished.Add(time.Minute)}, want: http.StatusConflict},
		"installer, later release": {entry: &store.UpgradeHistoryEntry{ToVersion: "v1.2.0", OccurredAt: finished.Add(time.Minute)}, want: http.StatusConflict},
		"history unreadable":       {broken: true, want: http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			rt, cookie, _ := newSelfUpgradeRouter(t, true, nil)
			rt.selfUpgrade.restore = func(context.Context, []string) error { return nil }
			if tt.broken {
				rt.upgradeHistory = brokenUpgradeHistory{rt.upgradeHistory}
			}
			if tt.entry != nil {
				db, ok := rt.upgradeHistory.(*store.DB)
				if !ok {
					t.Fatal("history store is not the database")
				}
				tt.entry.Kind = "upgraded"
				if _, _, err := db.InsertUpgradeHistory(context.Background(), *tt.entry); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(t.TempDir(), "f")
			if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := selfupgrade.NewRestorePoints(rt.dataDir).Create(selfupgrade.RestorePoint{ID: "rp-su", AttemptID: "su", Version: "v1.0.0", CreatedAt: finished}, file, file, ""); err != nil {
				t.Fatal(err)
			}
			if err := selfupgrade.NewJournal(rt.dataDir).Save(selfupgrade.Attempt{
				ID: "su", FromVersion: "v1.0.0", ToVersion: "v1.1.0", Outcome: selfupgrade.OutcomeFailed,
				FailedStep: selfupgrade.StepHealth, Error: "boom", StartedAt: finished, FinishedAt: finished,
			}); err != nil {
				t.Fatal(err)
			}
			code, body := suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/su/rollback", "")
			if code != tt.want {
				t.Fatalf("rollback = %d %s, want %d", code, body, tt.want)
			}
		})
	}
}
