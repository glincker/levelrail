package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

func TestSupplyChainSearch_MatchesRunningAppsTheCallerCanRead(t *testing.T) {
	rt, db, svc, _ := newSupplyChainTestRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	for _, app := range []string{"open-app", "secret-app", "bare-app"} {
		seedScheduledTaskApp(t, db, app)
	}
	seedSupplyChainAttempt(t, db, svc, "open-app", "dep_open", time.Now())
	seedSupplyChainAttempt(t, db, svc, "secret-app", "dep_secret", time.Now())
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_bare", ServiceName: "bare-app", Image: "bare:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := svc.SaveSettings(ctx, "open-app", supplychain.SettingsPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ScanNow(ctx, "open-app", "dep_open"); err != nil {
		t.Fatal(err)
	}
	reader := storeUserWithAbilitiesForTest(t, db, "sc-search@example.com", []string{AbilityRead})
	cookie := sessionCookieForTest(t, rt, reader.ID)
	attachTestPolicy(t, db, "deny-secret-search", "Deny", AbilityRead, "app:secret-app", store.PrincipalTypeUser, reader.ID)

	search := func(query string) supplychain.SearchResult {
		t.Helper()
		rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/supply-chain/search?"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("search %s = %d %s", query, rec.Code, rec.Body.String())
		}
		var out supplychain.SearchResult
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := search("q=MUSL")
	if len(got.Matches) != 1 || got.Matches[0].App != "open-app" || got.Matches[0].Version != "1.2" ||
		len(got.Matches[0].FixedVersions) != 1 || got.Matches[0].FixedVersions[0] != "1.3" {
		t.Fatalf("package matches = %+v", got.Matches)
	}
	if got.Coverage.RunningApps != 2 || got.Coverage.SearchedApps != 1 || len(got.Coverage.Unsearched) != 1 || got.Coverage.Unsearched[0].App != "bare-app" {
		t.Fatalf("coverage = %+v", got.Coverage)
	}
	if got := search("q=musl&version=9.9"); len(got.Matches) != 0 {
		t.Errorf("version filter matches = %+v", got.Matches)
	}
	adv := search("q=cve-1&kind=advisory")
	if len(adv.Matches) != 1 || adv.Matches[0].App != "open-app" || adv.Matches[0].Package != "musl" || adv.Matches[0].FixedVersions[0] != "1.3" {
		t.Fatalf("advisory matches = %+v", adv.Matches)
	}
	if rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/supply-chain/search?q=", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("empty query = %d, want 400", rec.Code)
	}

	// Records without an index are rebuilt from the SBOM document.
	if _, err := db.ExecContext(ctx, `DELETE FROM supply_chain_index`); err != nil {
		t.Fatal(err)
	}
	if got := search("q=busybox"); len(got.Matches) != 1 || got.Matches[0].App != "open-app" {
		t.Errorf("rebuilt index matches = %+v", got.Matches)
	}
}

func TestSupplyChainSearch_RequiresAuth(t *testing.T) {
	rt, _, _, _ := newSupplyChainTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, "/api/v1/supply-chain/search?q=musl"}})
}
