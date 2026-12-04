package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestBackupReadiness_Assess(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	ago := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339) }
	th := readinessThresholds{MaxBackupAgeHours: 30, MaxVerifyAgeHours: 336, MaxCopyLagHours: 6}
	remote := readinessTarget{known: true, endpoint: "https://s3.example.com"}
	local := readinessTarget{known: true, endpoint: store.LocalEndpointScheme + "x"}
	node := readinessTarget{known: true, endpoint: backup.AgentEndpointScheme + "n1"}
	health := func(backupAge int, verifyAge int) *backup.ResourceHealth {
		h := &backup.ResourceHealth{TargetID: "p", LastBackup: &backup.HealthBackup{ID: "b1", At: ago(backupAge)}}
		if verifyAge >= 0 {
			d := &backup.DrillSummary{Status: store.DrillStatusPassed, At: ago(verifyAge)}
			h.LastDrill, h.LastVerifiedRestore = d, d
		}
		return h
	}
	failedDrill := health(1, 24)
	failedDrill.LastDrill = &backup.DrillSummary{Status: store.DrillStatusFailed, At: ago(1)}
	badTime := health(1, 1)
	badTime.LastBackup.At = "soon"
	copySettings := store.BackupCopySettings{Enabled: true, TargetID: "s", EnabledAt: ago(1000)}
	targets := map[string]readinessTarget{"s": remote}
	copied := store.BackupCopy{BackupHistoryID: "b1", TargetID: "s", Status: store.BackupCopySucceeded, BackupFinished: ago(2), CopiedAt: ago(1)}
	failed := store.BackupCopy{BackupHistoryID: "b1", TargetID: "s", Status: store.BackupCopyFailed, BackupFinished: ago(2)}

	cases := []struct {
		name   string
		in     readinessInput
		want   string
		offBox string
		window bool
	}{
		{"fresh remote verified", readinessInput{health: health(2, 24), target: remote}, readinessReady, offBoxPrimary, true},
		{"no health", readinessInput{}, readinessNotReady, offBoxNone, false},
		{"never verified", readinessInput{health: health(2, -1), target: remote}, readinessUnknown, offBoxPrimary, true},
		{"stale backup", readinessInput{health: health(100, 24), target: remote}, readinessAtRisk, offBoxPrimary, true},
		{"stale proof", readinessInput{health: health(2, 500), target: remote}, readinessAtRisk, offBoxPrimary, true},
		{"drill failed", readinessInput{health: failedDrill, target: remote}, readinessNotReady, offBoxPrimary, true},
		{"unreadable time", readinessInput{health: badTime, target: remote}, readinessUnknown, offBoxPrimary, false},
		{"missing target", readinessInput{health: health(2, 24)}, readinessUnknown, offBoxUnknown, false},
		{"node directory", readinessInput{health: health(2, 24), target: node}, readinessUnknown, offBoxUnknown, false},
		{"local only", readinessInput{health: health(2, 24), target: local}, readinessAtRisk, offBoxNone, false},
		{"local with copy", readinessInput{health: health(2, 24), target: local, settings: copySettings, targets: targets, copies: []store.BackupCopy{copied}}, readinessReady, offBoxCopied, true},
		{"copy failed", readinessInput{health: health(2, 24), target: remote, settings: copySettings, targets: targets, copies: []store.BackupCopy{failed}}, readinessAtRisk, offBoxPrimary, true},
		{"copy lagging", readinessInput{health: health(10, 24), target: remote, settings: copySettings, targets: targets}, readinessAtRisk, offBoxPrimary, true},
		{"key unconfirmed", readinessInput{health: health(2, 24), target: remote, keyUnconfirmed: true}, readinessUnknown, offBoxPrimary, true},
	}
	for _, c := range cases {
		c.in.row = backup.CoverageRow{Kind: store.BackupResourceKindDatabase, Name: "pg", State: backup.CoverageVerified}
		got := assessReadiness(c.in, th, now)
		if got.Verdict != c.want || got.OffBox != c.offBox || (got.LossWindowSeconds != nil) != c.window {
			t.Errorf("%s: verdict=%s offbox=%s window=%v reasons=%+v", c.name, got.Verdict, got.OffBox, got.LossWindowSeconds, got.Reasons)
		}
	}
	if v, _ := summarizeReadiness(nil); v != readinessUnknown {
		t.Errorf("empty fleet verdict = %s", v)
	}
}

func TestBackupReadiness_RouteListsResources(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, "/api/v1/backups/readiness"}})
	seedDatabaseForCoverage(t, db, "pg")
	seedServiceWithVolume(t, db)
	if err := db.SetBackupCopySettings(context.Background(), false, "", ""); err != nil {
		t.Fatal(err)
	}
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/readiness", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backupReadinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Verdict != readinessNotReady || got.Summary.NotReady != 2 || got.Thresholds.MaxBackupAgeHours != defaultReadinessBackupAgeHours {
		t.Fatalf("response = %+v", got)
	}
}
