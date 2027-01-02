package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHandleSearchAllLogs_MergesAppsNewestFirst(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	err := tdb.WriteLogBatch(context.Background(), []telemetry.LogEntry{
		{ResourceID: "service:web", Stream: "stdout", Timestamp: now.Add(-2 * time.Minute), Message: "boom in web"},
		{ResourceID: "service:api", Stream: "stdout", Timestamp: now.Add(-time.Minute), Message: "boom in api"},
		{ResourceID: "service:api", Stream: "stdout", Timestamp: now, Message: "all quiet"},
	})
	if err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	rec := httptest.NewRecorder()
	url := "/api/v1/logs/search?q=boom&from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Add(time.Minute).Format(time.RFC3339)
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, url, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Entries) != 2 || got.Entries[0].App != "api" || got.Entries[1].App != "web" {
		t.Fatalf("entries = %+v, want api then web", got.Entries)
	}
	if got.AppsSearched != 2 || got.Truncated {
		t.Errorf("searched=%d truncated=%v", got.AppsSearched, got.Truncated)
	}
}

func TestHandleSearchAllLogs_LimitKeepsNewestAndCountsAll(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	now := time.Now().UTC().Truncate(time.Second)
	// Apps are read in name order, so the newest line sits in the first one.
	for i, n := range []string{"alpha", "beta", "gamma"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		var batch []telemetry.LogEntry
		for j := range 5 {
			batch = append(batch, telemetry.LogEntry{ResourceID: "service:" + n, Stream: "stdout", Timestamp: now.Add(-time.Duration(j*3+i) * time.Minute), Message: "boom"})
		}
		if err := tdb.WriteLogBatch(context.Background(), batch); err != nil {
			t.Fatal(err)
		}
	}

	rec := httptest.NewRecorder()
	url := "/api/v1/logs/search?limit=2&from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Add(time.Minute).Format(time.RFC3339)
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, url, ""))
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("status = %d, decode: %v", rec.Code, err)
	}
	if len(got.Entries) != 2 || got.Entries[0].App != "alpha" || got.Entries[1].App != "beta" {
		t.Fatalf("entries = %+v, want alpha then beta", got.Entries)
	}
	if got.Total != 15 || !got.Truncated || got.AppsSearched != 3 {
		t.Errorf("total=%d truncated=%v searched=%d, want 15, true, 3", got.Total, got.Truncated, got.AppsSearched)
	}
}

func TestHandleSearchAllLogs_NoAppSourceSkipsNoApps(t *testing.T) {
	rt, db, _ := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) {
		return "1", k == "APP_LOG_SEARCH_ALL_MAX_APPS"
	})
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/logs/search?source=hub", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AppsSkipped != 0 || got.Truncated {
		t.Errorf("skipped=%d truncated=%v, want 0, false", got.AppsSkipped, got.Truncated)
	}
}

func TestNewestLogHits_CutsAndClearsTheRest(t *testing.T) {
	now := time.Now()
	hits := make([]allLogHit, 0, 3)
	for i, app := range []string{"old", "new", "mid"} {
		hits = append(hits, allLogHit{app: app, e: telemetry.LogEntry{Timestamp: now.Add(time.Duration(i%2*2+i/2) * time.Minute)}})
	}
	got := newestLogHits(hits, 2)
	if len(got) != 2 || got[0].app != "new" || got[1].app != "mid" || hits[2].app != "" {
		t.Fatalf("got = %+v, backing = %+v", got, hits)
	}
}

func TestHandleSearchAllLogs_SkipsAppsTheTokenCannotRead(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := tdb.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:" + n, Stream: "stdout", Timestamp: now, Message: "hello " + n}}); err != nil {
			t.Fatal(err)
		}
	}
	tok := seedMatrixToken(t, db, "scoped-tok", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-api", "Deny", "*", "app:api", store.PrincipalTypeToken, "scoped-tok")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs/search?from="+now.Add(-time.Hour).Format(time.RFC3339)+"&to="+now.Add(time.Minute).Format(time.RFC3339), nil)
	bearer(tok)(req)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0].App != "web" || got.AppsSearched != 1 {
		t.Fatalf("scoped token sees %+v, want only web", got)
	}
}

func TestHandleSearchAllLogs_ScopedTokensSearchOnlyTheirOrg(t *testing.T) {
	f := newOrgFixture(t)
	ctx := context.Background()
	tdb := newTestTelemetryDB(t)
	f.rt.telemetry = telemetry.NewLocalFederator(tdb)
	now := time.Now().UTC().Truncate(time.Second)
	for _, app := range []string{appA, appA2, appB} {
		if err := tdb.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:" + app, Stream: "stdout", Timestamp: now, Message: "hello " + app}}); err != nil {
			t.Fatal(err)
		}
	}
	// A scope only narrows its owner, so the org B token needs an org B owner.
	ownerB, err := f.rt.createLocalUserInTeam(ctx, "logs-owner@org-b.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleOwner), teamB, store.TeamRoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(id, team, project string) string {
		plain := "logs-scoped-" + id
		owner := f.members[store.TeamRoleOwner].ID
		if team == teamB {
			owner = ownerB.ID
		}
		if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, OwnerUserID: owner}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.SetAPITokenScope(ctx, store.APITokenScope{TokenID: id, TeamID: team, ProjectID: project, Role: store.TeamRoleOwner}); err != nil {
			t.Fatal(err)
		}
		return plain
	}
	url := "/api/v1/logs/search?from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Add(time.Minute).Format(time.RFC3339)
	apps := func(tok string) string {
		code, body := teamDo(t, f.rt, http.MethodGet, url, "", bearer(tok))
		if code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", code, body)
		}
		var got allLogsResponse
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, e := range got.Entries {
			seen[e.App] = true
		}
		out := ""
		for _, a := range []string{appA, appA2, appB} {
			if seen[a] {
				out += a + ","
			}
		}
		return out
	}
	if got := apps(mk("org-a", teamA, "")); got != appA+","+appA2+"," {
		t.Errorf("org A token sees %q, want only org A apps", got)
	}
	if got := apps(mk("org-b", teamB, "")); got != appB+"," {
		t.Errorf("org B token sees %q, want only org B apps", got)
	}
	if got := apps(mk("proj-a", teamA, projA)); got != appA+"," {
		t.Errorf("project A token sees %q, want only its project app", got)
	}
}

func TestHandleCreateApp_VolumesAreStoredBeforeFirstContainer(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := `{"name":"vol-app","image":"levelrail/x:1","port":4000,"volumes":[{"name":"data","container_path":"/data"}]}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(context.Background(), "vol-app")
	if err != nil {
		t.Fatal(err)
	}
	if len(svc.Volumes) != 1 || svc.Volumes[0].ContainerPath != "/data" || svc.Volumes[0].Name != store.ServiceVolumeName("vol-app", "data") {
		t.Fatalf("stored volumes = %+v, want data at /data", svc.Volumes)
	}
}
