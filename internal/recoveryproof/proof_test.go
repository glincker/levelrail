package recoveryproof

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var testNow = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)

func stamp(ago time.Duration) string { return testNow.Add(-ago).Format(time.RFC3339) }

func backup(id string, ago time.Duration) store.BackupHistory {
	return store.BackupHistory{ID: id, DatabaseName: "orders", Status: store.BackupStatusSucceeded, StartedAt: stamp(ago)}
}

func drill(id, backupID, status string, ago time.Duration) store.BackupDrill {
	return store.BackupDrill{
		ID: id, BackupHistoryID: backupID, ResourceKind: store.BackupResourceKindDatabase, DatabaseName: "orders",
		Status: status, RestoreOK: status == store.DrillStatusPassed, DurationMS: 4000, StartedAt: stamp(ago), FinishedAt: stamp(ago),
	}
}

var orders = Resource{Kind: store.BackupResourceKindDatabase, Name: "orders"}

func TestEvaluateStates(t *testing.T) {
	const h = time.Hour
	passed, failed := store.DrillStatusPassed, store.DrillStatusFailed
	tests := []struct {
		name   string
		rec    Records
		want   State
		window time.Duration
	}{
		{"no records", Records{}, StateNotProven, -1},
		{"backup never drilled", Records{Backups: []store.BackupHistory{backup("b", h)}}, StateNotProven, -1},
		{"drilled", Records{
			Backups: []store.BackupHistory{backup("new", h), backup("b", 5*h)},
			Drills:  []store.BackupDrill{drill("d", "b", passed, 2*h)},
		}, StateProven, 5 * h},
		{"proof too old", Records{
			Backups: []store.BackupHistory{backup("b", 400*h)},
			Drills:  []store.BackupDrill{drill("d", "b", passed, 300*h)},
		}, StateStale, 400 * h},
		{"later failure", Records{
			Backups: []store.BackupHistory{backup("b", 5*h)},
			Drills:  []store.BackupDrill{drill("d", "b", passed, 2*h), drill("f", "b", failed, h)},
		}, StateFailed, 5 * h},
		{"backup pruned", Records{Drills: []store.BackupDrill{drill("d", "gone", passed, h)}}, StateNotProven, -1},
		{"verified restore", Records{
			Backups:       []store.BackupHistory{backup("b", 3*h)},
			Restores:      []store.RestoreHistory{{ID: "r", DatabaseName: "orders", BackupHistoryID: "b", Status: store.BackupStatusSucceeded, StartedAt: stamp(h), FinishedAt: stamp(h)}},
			Verifications: []store.RestoreVerification{{RestoreHistoryID: "r", Verdict: store.RestoreVerdictPass, DurationMS: 900}},
		}, StateProven, 3 * h},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := Evaluate(orders, tc.rec, DefaultThresholds(), testNow)
			if p.State != tc.want {
				t.Errorf("state = %s, want %s", p.State, tc.want)
			}
			got := time.Duration(-1)
			if p.Data != nil {
				got = p.Data.Window
			}
			if got != tc.window {
				t.Errorf("window = %s, want %s", got, tc.window)
			}
		})
	}
}

func TestEvaluateAppMissingComponentIsNotProven(t *testing.T) {
	rec := Records{
		Backups: []store.BackupHistory{backup("b", time.Hour)},
		Drills:  []store.BackupDrill{drill("d", "b", store.DrillStatusPassed, time.Hour)},
	}
	vol := Resource{Kind: store.BackupResourceKindVolume, App: "shop", Name: "uploads"}
	got := EvaluateApp("shop", []Resource{orders, vol}, rec, DefaultThresholds(), testNow)
	if got.State != StateNotProven || got.RecoveryDuration != nil || got.DataWindow != nil {
		t.Errorf("got %s %v %v, want not_proven with no figures", got.State, got.RecoveryDuration, got.DataWindow)
	}
}

func TestThresholdsFromRejectsBadValue(t *testing.T) {
	if _, err := ThresholdsFrom(func(string) (string, bool) { return "soon", true }); err == nil {
		t.Error("want error")
	}
}
