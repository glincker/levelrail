package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestBackupReadiness_Assess(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	ago := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339) }
	th := readinessThresholds{MaxBackupAgeHours: 30, MaxVerifyAgeHours: 336, MaxCopyLagHours: 6, MaxRunningHours: 6}
	remote := readinessTarget{known: true, endpoint: "https://s3.example.com", remote: true}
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

	hidden := health(10, 24)
	hidden.LastFinished = &backup.HealthBackup{Status: store.BackupStatusFailed, At: ago(5)}
	hidden.LastAttempt = &backup.HealthBackup{Status: store.BackupStatusRunning, At: ago(1)}
	stuck := health(2, 24)
	stuck.LastAttempt = &backup.HealthBackup{Status: store.BackupStatusRunning, At: ago(7)}

	cases := []struct {
		name   string
		in     readinessInput
		want   string
		offBox string
		window bool
	}{
		{"fresh remote verified", readinessInput{health: health(2, 24), target: remote}, readinessReady, offBoxPrimary, true},
		{"running hides failure", readinessInput{health: hidden, target: remote}, readinessAtRisk, offBoxPrimary, true},
		{"stuck running", readinessInput{health: stuck, target: remote}, readinessUnknown, offBoxPrimary, true},
		{"unproven endpoint", readinessInput{health: health(2, 24), target: readinessTarget{known: true, endpoint: "https://127.0.0.1"}}, readinessUnknown, offBoxUnknown, false},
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

func TestBackupReadiness_RemoteProof(t *testing.T) {
	rt, db, _ := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	ctx := context.Background()
	rt.publicHost = "198.51.100.7"
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	rt.lookupHost = func(_ context.Context, h string) ([]string, error) {
		switch h {
		case "s3.example.com":
			return []string{"203.0.113.9"}, nil
		case "back.example.com":
			return []string{"203.0.113.9", "198.51.100.7"}, nil
		case "node.example.com":
			return []string{"192.0.2.44"}, nil
		}
		return nil, errors.New("no such host")
	}
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Address: "192.0.2.44:9000", Status: store.NodeStatusOnline}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "minio", Image: "x", Domains: []string{"files.example.com"}}); err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"": true, "https://s3.example.com": true, "sftp+203.0.113.9:22": true, "dav+https://s3.example.com/x": true,
		"http://127.0.0.1:9000": false, "http://[::1]:9000": false, "http://0.0.0.0": false, "sftp+169.254.1.1:22": false,
		"http://localhost:9000": false, "http://minio:9000": false, "dav+https://files.example.com/": false,
		"https://back.example.com": false, "https://node.example.com": false, "sftp+192.0.2.44:22": false,
		"https://198.51.100.7": false, "https://missing.example.com": false, "http://host.docker.internal": false,
	}
	list := []store.BackupTarget{}
	for e := range cases {
		list = append(list, store.BackupTarget{ID: e, Endpoint: e})
	}
	got := rt.readinessTargets(ctx, list)
	for e, want := range cases {
		if got[e].remote != want {
			t.Errorf("%q remote = %v, want %v", e, got[e].remote, want)
		}
	}
}

func TestBackupReadiness_RecreatedResourceInheritsNothing(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	start := func(h store.BackupHistory) {
		t.Helper()
		h.TargetID, h.ObjectKey = "t", h.ID
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, h.ID, store.BackupStatusSucceeded, 1, "", h.StartedAt, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t", Name: "t", Provider: store.BackupProviderAWS, Region: "r", Bucket: "b"}); err != nil {
		t.Fatal(err)
	}
	svc := store.DesiredService{Name: "web", Image: "x"}
	for i := 0; i < 2; i++ {
		seedDatabaseForCoverage(t, db, "pg")
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			break
		}
		start(store.BackupHistory{ID: "olddb", DatabaseName: "pg", StartedAt: "2020-01-01T00:00:00Z"})
		start(store.BackupHistory{ID: "oldvol", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", StartedAt: "2020-01-01T00:00:00Z"})
		if err := db.DeleteDesiredDatabase(ctx, "pg"); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteDesiredService(ctx, "web"); err != nil {
			t.Fatal(err)
		}
	}
	health, err := (&backup.Protection{Store: db}).Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range health {
		if h.LastBackup != nil || h.BackupCount != 0 {
			t.Errorf("%s/%s inherited %+v", h.Kind, h.ResourceName, h.LastBackup)
		}
	}
}

func TestBackupReadiness_HealthKeepsFailureBehindRunningRetry(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedDatabaseForCoverage(t, db, "pg")
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t", Name: "t", Provider: store.BackupProviderAWS, Region: "r", Bucket: "b"}); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{store.BackupStatusSucceeded, store.BackupStatusFailed, store.BackupStatusRunning} {
		at := time.Now().UTC().Add(time.Duration(i+1) * time.Minute).Format(time.RFC3339)
		if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: status, DatabaseName: "pg", TargetID: "t", ObjectKey: status, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if status == store.BackupStatusRunning {
			continue
		}
		if err := db.FinishBackupHistory(ctx, status, status, 1, "", at, ""); err != nil {
			t.Fatal(err)
		}
	}
	health, err := (&backup.Protection{Store: db}).Health(ctx)
	if err != nil || len(health) != 1 {
		t.Fatalf("health = %+v, err = %v", health, err)
	}
	h := health[0]
	if h.LastFinished == nil || h.LastFinished.Status != store.BackupStatusFailed || h.State != backup.HealthWarning {
		t.Errorf("state = %s, last finished = %+v", h.State, h.LastFinished)
	}
}
