package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// dirtyFleetApp leaves web with one env change waiting.
func dirtyFleetApp(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newTimelineRouter(t)
	snapshotFor(t, db, nil)
	putApp(t, rt, cookie, `{"image":"nginx:1","port":80,"env":{"A":"2"}}`)
	return rt, db, cookie
}

func fleetPendingFor(t *testing.T, rt *Router, db *store.DB, abilities []string, denyDeploy bool) fleetPendingResponse {
	t.Helper()
	user := storeUserWithAbilitiesForTest(t, db, "fleet@example.com", abilities)
	if denyDeploy {
		attachTestPolicy(t, db, "deny-web", "Deny", AbilityDeploy, "app:web", store.PrincipalTypeUser, user.ID)
	}
	req := authedRequest(t, sessionCookieForTest(t, rt, user.ID), http.MethodGet, "/api/v1/pending-changes", "")
	// Called directly: the route line is registered in routes_core_apps.go.
	rec := httptest.NewRecorder()
	rt.requireAbility(AbilityRead, rt.handleFleetPendingChanges)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet pending = %d %s", rec.Code, rec.Body.String())
	}
	return decodeBody[fleetPendingResponse](t, rec.Body.Bytes())
}

func TestPendingChangesFleet_ListsOnlyDeployableApps(t *testing.T) {
	for _, denied := range []bool{false, true} {
		rt, db, _ := dirtyFleetApp(t)
		got := fleetPendingFor(t, rt, db, []string{AbilityRead, AbilityDeploy}, denied)
		if (len(got.Apps) == 1) == denied {
			t.Errorf("denied = %v, apps = %+v", denied, got.Apps)
		}
	}
}

func TestPendingChangesFleet_KeyNamesNeedReadSensitive(t *testing.T) {
	for _, sensitive := range []bool{false, true} {
		rt, db, _ := dirtyFleetApp(t)
		abilities := []string{AbilityRead, AbilityDeploy}
		if sensitive {
			abilities = append(abilities, AbilityReadSensitive)
		}
		got := fleetPendingFor(t, rt, db, abilities, false)
		if len(got.Apps) != 1 || len(got.Apps[0].Changes) != 1 {
			t.Fatalf("apps = %+v", got.Apps)
		}
		if keys := got.Apps[0].Changes[0].Keys; slices.Contains(keys, "A") != sensitive {
			t.Errorf("sensitive = %v, keys = %v", sensitive, keys)
		}
	}
}

func TestBulkApply_PendingChanges(t *testing.T) {
	tests := []struct {
		name string
		set  func(ctx context.Context, db *store.DB) error
		want string
	}{
		{"running", func(context.Context, *store.DB) error { return nil }, bulkStatusOK},
		{"stopped", func(ctx context.Context, db *store.DB) error {
			return db.UpdateServiceSuspended(ctx, "web", true)
		}, bulkStatusSkipped},
		{"locked", func(ctx context.Context, db *store.DB) error {
			return db.SetAppProtection(ctx, "web", "demo week", "admin")
		}, bulkStatusSkipped},
		{"offline", func(ctx context.Context, db *store.DB) error {
			return moveToOfflineNode(ctx, db, "web")
		}, bulkStatusSkipped},
		{"protected environment", func(_ context.Context, db *store.DB) error {
			putWebInEnvironment(t, db, true)
			return nil
		}, bulkStatusSkipped},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := dirtyFleetApp(t)
			if err := tc.set(context.Background(), db); err != nil {
				t.Fatal(err)
			}
			before, _, _ := rwRestarts(t, db)
			for _, dry := range []string{"true", "false"} {
				_, resp := bulkCall(t, rt, cookie, `{"action":"apply-pending","names":["web"],"dry_run":`+dry+`}`)
				want := tc.want
				if dry == "true" && want == bulkStatusOK {
					want = bulkStatusWouldRun
				}
				if len(resp.Results) != 1 || resp.Results[0].Status != want {
					t.Fatalf("dry_run %s: results = %+v, want %s", dry, resp.Results, want)
				}
				if want != bulkStatusOK && want != bulkStatusWouldRun && resp.Results[0].Message == "" {
					t.Error("skip without a reason")
				}
				after, _, _ := rwRestarts(t, db)
				if (after != before) != (want == bulkStatusOK) {
					t.Errorf("dry_run %s: nonce %q to %q", dry, before, after)
				}
			}
		})
	}
}
