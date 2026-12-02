package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

func TestFleetWidgetRoutesAreOrgReviewed(t *testing.T) {
	for _, k := range []string{"GET /api/v1/security/findings", "GET /api/v1/security/certificates/expiring", "GET /api/v1/backups/fleet"} {
		if !tenantRoutes[k] {
			t.Errorf("%s filters by caller scope and must be a reviewed tenant route", k)
		}
	}
}

func TestBackupsFleet_CallerSeesOnlyVisibleResources(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedSearchApps(t, db, "mine", "theirs")
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	for i, app := range []string{"mine", "theirs"} {
		id := "run-" + app
		h := store.BackupHistory{ID: id, ResourceKind: store.BackupResourceKindVolume, ServiceName: app, VolumeName: "data", TargetID: "bkt_1",
			ObjectKey: id, StartedAt: now.Add(time.Duration(-i) * time.Minute).Format(time.RFC3339)}
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatalf("start %s: %v", app, err)
		}
		if err := db.FinishBackupHistory(ctx, id, store.BackupStatusSucceeded, 10, "sum", "", now.Format(time.RFC3339)); err != nil {
			t.Fatalf("finish %s: %v", app, err)
		}
	}
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-theirs", "Deny", "*", "app:theirs", store.PrincipalTypeToken, "reader")

	get := func(tok string) backupsFleetResponse {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/backups/fleet", nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET fleet = %d %s", rec.Code, rec.Body.String())
		}
		var out backupsFleetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}
	if got := get(root); len(got.Runs) != 2 || got.Succeeded != 2 {
		t.Fatalf("root sees %+v", got)
	}
	got := get(reader)
	if len(got.Runs) != 1 || got.Runs[0].Resource != "mine/data" || got.Succeeded != 1 {
		t.Fatalf("reader must only see the visible app: %+v", got)
	}
}

func TestRollupDrillsCountsNewestPerResource(t *testing.T) {
	drills := []store.BackupDrill{
		{DatabaseName: "a", Status: store.DrillStatusFailed, StartedAt: "2026-12-01T10:00:00Z"},
		{DatabaseName: "a", Status: store.DrillStatusPassed, StartedAt: "2026-11-30T10:00:00Z"},
		{ServiceName: "app", VolumeName: "v", Status: store.DrillStatusPassed, StartedAt: "2026-11-29T10:00:00Z"},
	}
	got := rollupDrills(drills)
	if got.Resources != 2 || got.Failed != 1 || got.Passed != 1 || got.LastStatus != store.DrillStatusFailed {
		t.Fatalf("rollup: %+v", got)
	}
}

func TestFoldFindingsAndTop(t *testing.T) {
	var out securityFindingsResponse
	var rows []findingsAppRow
	foldFindings(&out, &rows, findingsAppRow{App: "clean"})
	foldFindings(&out, &rows, findingsAppRow{App: "a", Vulnerabilities: supplychain.Counts{High: 2}, Secrets: 1})
	foldFindings(&out, &rows, findingsAppRow{App: "b", Vulnerabilities: supplychain.Counts{Critical: 1}})
	if out.Apps != 3 || out.AppsWithFinding != 2 || out.Vulnerabilities.High != 2 || out.Vulnerabilities.Critical != 1 || out.Secrets != 1 {
		t.Fatalf("totals: %+v", out)
	}
	if top := topFindingApps(rows, 1); len(top) != 1 || top[0].App != "b" {
		t.Fatalf("top: %+v", top)
	}
}

func TestPickExpiringHidesUnownedAndProxy(t *testing.T) {
	in := []certificateStatus{
		{Domain: "soon.example", Apps: []string{"web"}, DaysLeft: 5, NotAfter: time.Unix(500, 0)},
		{Domain: "later.example", Apps: []string{"web"}, DaysLeft: 20, NotAfter: time.Unix(900, 0)},
		{Domain: "far.example", Apps: []string{"web"}, DaysLeft: 90},
		{Domain: "unowned.example", DaysLeft: 1},
		{Domain: "proxy.example", Apps: []string{"x"}, Source: "proxy", DaysLeft: 1},
	}
	items, total := pickExpiring(in, 30, 10)
	if total != 2 || len(items) != 2 || items[0].Domain != "soon.example" {
		t.Fatalf("items: %+v total %d", items, total)
	}
}
