package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// newGuardedProject has a protected app, an app at its disruption budget and a free one.
func newGuardedProject(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newSafetyRouter(t, inspectResolver{})
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "guarded"}))
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "nginx:1", Port: 80},
		{Name: "locked", Image: "nginx:1", Port: 81},
		{Name: "budget", Image: "nginx:1", Port: 82, Replicas: 3, Strategy: "rolling"},
	} {
		must(db.SaveDesiredService(ctx, svc))
		must(db.UpdateServiceProject(ctx, svc.Name, "proj_1"))
	}
	must(db.SetAppProtection(ctx, "locked", "billing", "admin"))
	must(db.SetRolloutPolicy(ctx, store.RolloutPolicy{ServiceName: "budget", MaxSurge: "1", MaxUnavailable: "2", MinAvailable: "2"}))
	return rt, db, cookie
}

func guardedNonce(t *testing.T, db *store.DB, name string) string {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return svc.RestartNonce
}

func TestProjectRestartRespectsGuards(t *testing.T) {
	for _, tc := range []struct {
		query         string
		wantRestarted int
		wantSkipped   string
	}{
		{"", 1, "budget,locked"},
		{"?force=true", 2, "locked"},
	} {
		rt, db, cookie := newGuardedProject(t)
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/restart"+tc.query, ""))
		var got struct {
			RestartedCount int `json:"restarted_count"`
			Skipped        []struct {
				Name   string `json:"name"`
				Reason string `json:"reason"`
			} `json:"skipped"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v body=%s", err, rec.Body.String())
		}
		var names []string
		for _, s := range got.Skipped {
			if s.Reason == "" {
				t.Errorf("%q: %s skipped without a reason", tc.query, s.Name)
			}
			names = append(names, s.Name)
		}
		if got.RestartedCount != tc.wantRestarted || strings.Join(names, ",") != tc.wantSkipped {
			t.Errorf("%q: restarted=%d skipped=%v, want %d and %s", tc.query, got.RestartedCount, names, tc.wantRestarted, tc.wantSkipped)
		}
		if guardedNonce(t, db, "locked") != "" {
			t.Errorf("%q: protected app was restarted", tc.query)
		}
	}
}

func TestBulkRestartAndStopRespectGuards(t *testing.T) {
	for _, action := range []string{"restart", "stop"} {
		for _, dry := range []string{"true", "false"} {
			rt, db, cookie := newGuardedProject(t)
			body := `{"action":"` + action + `","names":["web","locked","budget"],"dry_run":` + dry + `}`
			code, resp := bulkCall(t, rt, cookie, body)
			if code != http.StatusMultiStatus {
				t.Fatalf("%s dry=%s: status = %d", action, dry, code)
			}
			got := bulkStatuses(resp)
			if got["locked"] != bulkStatusSkipped || got["budget"] != bulkStatusSkipped || got["web"] == bulkStatusSkipped {
				t.Errorf("%s dry=%s: statuses = %v", action, dry, got)
			}
			locked, err := db.GetDesiredService(context.Background(), "locked")
			if err != nil {
				t.Fatal(err)
			}
			if locked.Suspended || locked.RestartNonce != "" {
				t.Errorf("%s dry=%s: protected app changed", action, dry)
			}
		}
		rt, _, cookie := newGuardedProject(t)
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/bulk?force=true", `{"action":"`+action+`","names":["locked","budget"]}`))
		var resp bulkAppsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v body=%s", err, rec.Body.String())
		}
		got := bulkStatuses(resp)
		if got["locked"] != bulkStatusSkipped || got["budget"] == bulkStatusSkipped {
			t.Errorf("%s forced: statuses = %v, want force to override the budget only", action, got)
		}
	}
}

func TestProjectStopRespectsGuards(t *testing.T) {
	for _, tc := range []struct{ query, wantStopped, wantSkipped string }{
		{"", "web", "budget,locked"},
		{"?force=true", "budget,web", "locked"},
	} {
		rt, db, cookie := newGuardedProject(t)
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/stop"+tc.query, ""))
		got := decodeProjectLifecycleResponse(t, rec)
		var skipped []string
		for _, s := range got.SkippedApps {
			skipped = append(skipped, s.Name)
		}
		if strings.Join(got.SucceededApps, ",") != tc.wantStopped || strings.Join(skipped, ",") != tc.wantSkipped {
			t.Errorf("%q: stopped=%v skipped=%v, want %s and %s", tc.query, got.SucceededApps, skipped, tc.wantStopped, tc.wantSkipped)
		}
		locked, err := db.GetDesiredService(context.Background(), "locked")
		if err != nil {
			t.Fatal(err)
		}
		if locked.Suspended {
			t.Errorf("%q: protected app was stopped", tc.query)
		}
	}
}

func TestProjectRestartChecksEachApp(t *testing.T) {
	rt, db, _ := newGuardedProject(t)
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "scoped", Name: "scoped", TokenHash: hashToken("scoped-restart"), Abilities: []string{AbilityRead, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	attachTestPolicy(t, db, "no-deploy", "Deny", AbilityDeploy, "app:budget", store.PrincipalTypeToken, "scoped")
	attachTestPolicy(t, db, "no-read", "Deny", "*", "app:locked", store.PrincipalTypeToken, "scoped")

	rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/projects/proj_1/restart?force=true", "", "scoped-restart"))
	var got projectRestartResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if strings.Join(got.Apps, ",") != "web" || len(got.Skipped) != 1 || got.Skipped[0].Name != "budget" {
		t.Errorf("apps=%v skipped=%v, want web restarted and budget skipped", got.Apps, got.Skipped)
	}
	if strings.Contains(rec.Body.String(), "locked") {
		t.Errorf("an app the token cannot see was named: %s", rec.Body.String())
	}
	if guardedNonce(t, db, "budget") != "" || guardedNonce(t, db, "locked") != "" {
		t.Error("an app outside the token scope was restarted")
	}
}

func TestPutRolloutKeepsOmittedTimings(t *testing.T) {
	rt, db, cookie := newGuardedProject(t)
	put := func(body string) store.RolloutPolicy {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/rollout", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		p, _, err := db.GetRolloutPolicy(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	put(`{"progress_deadline":"10m","min_ready":"30s","drain_delay":"5s"}`)
	if p := put(`{"max_surge":"1"}`); p.ProgressDeadline != "10m" || p.MinReady != "30s" || p.DrainDelay != "5s" {
		t.Errorf("omitted timings = %+v, want them kept", p)
	}
	if p := put(`{"progress_deadline":"","min_ready":"0"}`); p.ProgressDeadline != "" || p.MinReady != "0" || p.DrainDelay != "5s" {
		t.Errorf("explicit values = %+v, want empty and zero applied", p)
	}
}

func TestProjectStopKeepsDatabasesOfSkippedApps(t *testing.T) {
	for _, tc := range []struct {
		name, query            string
		vault                  bool
		wantStopped, wantSkips string
	}{
		{name: "guarded", wantStopped: "spare-db,web-db", wantSkips: "budget-db,locked-db"},
		{name: "forced", query: "?force=true", wantStopped: "budget-db,spare-db,web-db", wantSkips: "locked-db"},
		{name: "unknown links", vault: true, wantSkips: "budget-db,locked-db,spare-db,web-db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newGuardedProject(t)
			ctx := context.Background()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"budget-db", "locked-db", "spare-db", "web-db"} {
				must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EngineRedis, Version: "7"}))
				must(db.UpdateDatabaseProject(ctx, name, "proj_1"))
			}
			must(db.SetServiceDatabaseEnvVar(ctx, "web", "REDIS_URL", &store.DatabaseEnvRef{Database: "web-db", Field: "url"}))
			must(db.UpdateServiceDatabaseAttachment(ctx, "locked", &store.DatabaseAttachment{DatabaseName: "locked-db", EnvVar: "REDIS_URL", Field: "url"}))
			must(db.SetServiceDatabaseEnvVar(ctx, "budget", "REDIS_URL", &store.DatabaseEnvRef{Database: "budget-db", Field: "url"}))
			if tc.vault {
				must(db.SetServiceVaultEnvVar(ctx, "locked", "OTHER", &store.VaultEnvRef{Path: "app", Key: "url"}))
			}

			rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/stop"+tc.query, ""))
			got := decodeProjectLifecycleResponse(t, rec)
			var skipped []string
			for _, s := range got.SkippedDatabases {
				skipped = append(skipped, s.Name)
				if s.Reason == "" {
					t.Errorf("%s skipped without a reason", s.Name)
				}
				d, err := db.GetDesiredDatabase(ctx, s.Name)
				must(err)
				if d.Suspended {
					t.Errorf("%s was reported skipped but stopped", s.Name)
				}
			}
			slices.Sort(skipped)
			slices.Sort(got.SucceededDatabases)
			if strings.Join(got.SucceededDatabases, ",") != tc.wantStopped || strings.Join(skipped, ",") != tc.wantSkips {
				t.Errorf("stopped=%v skipped=%v, want %q and %q", got.SucceededDatabases, skipped, tc.wantStopped, tc.wantSkips)
			}
		})
	}
}
