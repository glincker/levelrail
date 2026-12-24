package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// applyDetail changes env, applies with the given query and returns the newest event detail.
func applyDetail(t *testing.T, query string) string {
	t.Helper()
	rt, db, cookie := newTimelineRouter(t)
	snapshotFor(t, db, nil)
	putApp(t, rt, cookie, `{"image":"nginx:1","port":80,"env":{"A":"2"}}`)
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/apply-pending"+query, "", nil); code != http.StatusAccepted {
		t.Fatalf("apply = %d", code)
	}
	var tl timelineResponse
	tlJSON(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/timeline", "", &tl)
	if len(tl.Items) == 0 || tl.Items[0].Title != "Applied pending changes" {
		t.Fatalf("newest event = %+v", tl.Items)
	}
	return tl.Items[0].Detail
}

func TestPendingChangesApplyReasonEnvOnSet(t *testing.T) {
	if got := applyDetail(t, "?reason=env_apply_on_set"); !strings.Contains(got, "apps.env_apply_on_set is on") {
		t.Fatalf("detail %q does not name the reason", got)
	}
	if got := applyDetail(t, ""); strings.Contains(got, "env_apply_on_set") {
		t.Fatalf("detail %q names a reason nobody sent", got)
	}
}

func TestPendingChangesApplyUnknownReasonNotEchoed(t *testing.T) {
	got := applyDetail(t, "?reason=injected%20text")
	if strings.Contains(got, "injected") || strings.Contains(got, "env_apply_on_set") {
		t.Fatalf("detail %q echoed an unknown reason", got)
	}
}

func TestApplyPendingRestartChecks(t *testing.T) {
	tests := []struct {
		name string
		set  func(ctx context.Context, db *store.DB) error
		want int
		// wantRestart is false for a stopped app too: it answers 202 and applies on its next start.
		wantRestart bool
	}{
		{"running", func(context.Context, *store.DB) error { return nil }, http.StatusAccepted, true},
		{"stopped", func(ctx context.Context, db *store.DB) error {
			return db.UpdateServiceSuspended(ctx, "web", true)
		}, http.StatusAccepted, false},
		{"locked", func(ctx context.Context, db *store.DB) error {
			return db.SetAppProtection(ctx, "web", "demo week", "admin")
		}, http.StatusLocked, false},
		{"offline", func(ctx context.Context, db *store.DB) error {
			return moveToOfflineNode(ctx, db, "web")
		}, http.StatusConflict, false},
		{"over budget", func(ctx context.Context, db *store.DB) error {
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				return err
			}
			svc.Replicas, svc.Strategy = 3, "rolling"
			if err := db.SaveDesiredService(ctx, *svc); err != nil {
				return err
			}
			return db.SetRolloutPolicy(ctx, store.RolloutPolicy{ServiceName: "web", MaxSurge: "1", MaxUnavailable: "2", MinAvailable: "2"})
		}, http.StatusConflict, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newTimelineRouter(t)
			ctx := context.Background()
			snapshotFor(t, db, nil)
			putApp(t, rt, cookie, `{"image":"nginx:1","port":80,"env":{"A":"2"}}`)
			if err := tc.set(ctx, db); err != nil {
				t.Fatal(err)
			}
			before, attemptsBefore, _ := rwRestarts(t, db)
			if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/apply-pending", "", nil); code != tc.want {
				t.Fatalf("apply = %d, want %d", code, tc.want)
			}
			after, attempts, _ := rwRestarts(t, db)
			if (after != before) != tc.wantRestart || (attempts == attemptsBefore+1) != tc.wantRestart {
				t.Errorf("nonce %q to %q, attempts %d to %d, want restart = %v", before, after, attemptsBefore, attempts, tc.wantRestart)
			}
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			if svc.Suspended != (tc.name == "stopped") {
				t.Errorf("suspended = %v after apply", svc.Suspended)
			}
		})
	}
}

// newEnvRestartRouter is newRestartingWriteRouter with a live snapshot and web in an environment.
// dirty saves an env change after the snapshot, so it is pending.
func newEnvRestartRouter(t *testing.T, protected, dirty bool) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newRestartingWriteRouter(t)
	snapshotFor(t, db, nil)
	if dirty {
		saveWeb(t, db, func(svc *store.DesiredService) { svc.Env = map[string]string{"A": "2"} })
	}
	putWebInEnvironment(t, db, protected)
	return rt, db, cookie
}

func putWebInEnvironment(t *testing.T, db *store.DB, protected bool) {
	t.Helper()
	ctx := context.Background()
	for _, err := range []error{
		db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-20T00:00:00Z"}),
		db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "live", Protected: protected, CreatedAt: "2026-08-20T00:00:00Z"}),
		db.UpdateServiceProject(ctx, "web", "proj_1"),
		db.SetServiceEnvironment(ctx, "web", "env_prod"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestartInProtectedEnvironment(t *testing.T) {
	restart := restartingWrite{name: "restart", method: http.MethodPost, target: "/api/v1/apps/web/restart", okStatus: http.StatusOK}
	forced := restart
	forced.name, forced.target = "forced restart", restart.target+"?force=true"
	for _, c := range append(restartingWrites(), restart, forced) {
		isFile := strings.Contains(c.target, "/files")
		for _, tc := range []struct {
			name             string
			protected, dirty bool
			wantRefused      bool
		}{
			{"protected with pending changes", true, true, true},
			{"protected with nothing pending", true, false, isFile},
			{"normal environment with pending changes", false, true, false},
		} {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				rt, db, cookie := newEnvRestartRouter(t, tc.protected, tc.dirty)
				rec := rwServe(t, rt, cookie, c)
				nonce, attempts, _ := rwRestarts(t, db)
				if !tc.wantRefused {
					if rec.Code != c.okStatus || nonce == "" || attempts != 1 {
						t.Fatalf("got %d %s, nonce %q, %d attempts, want a restart", rec.Code, rec.Body.String(), nonce, attempts)
					}
					return
				}
				body := rec.Body.String()
				hinted := strings.Contains(body, hintRestartReleasesChanges) || strings.Contains(body, hintRuntimeChangeProtected)
				if rec.Code != http.StatusConflict || !hinted {
					t.Fatalf("got %d %s, want 409 with the approval hint", rec.Code, rec.Body.String())
				}
				if !rwUnchanged(t, db) || nonce != "" || attempts != 0 {
					t.Errorf("a refused request changed the app: nonce %q, %d attempts", nonce, attempts)
				}
			})
		}
	}
}

type unreadableAppliedStore struct{ *store.DB }

func (unreadableAppliedStore) GetAppliedConfig(context.Context, string) (*store.AppliedConfig, error) {
	return nil, errors.New("disk error")
}

func TestProtectedRestartUnreadablePendingStateRefuses(t *testing.T) {
	rt, db, cookie := newEnvRestartRouter(t, true, false)
	rt.apps = unreadableAppliedStore{db}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/restart", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), msgPendingUnknown) {
		t.Fatalf("got %d %s, want 409 saying the state is unknown", rec.Code, rec.Body.String())
	}
	if nonce, _, _ := rwRestarts(t, db); nonce != "" {
		t.Error("the app was restarted")
	}
}

func TestProtectedRestartWithoutSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dirty bool
		want  int
	}{
		{"old secret event only", false, http.StatusOK},
		{"unapplied env change", true, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := newTimelineRouter(t)
			if err := db.AddAppEvent(context.Background(), store.AppEvent{AppName: "web", Kind: store.AppEventSecretChange, Keys: []string{"TOKEN"}, Title: "Secret set: TOKEN"}); err != nil {
				t.Fatal(err)
			}
			saveWeb(t, db, func(svc *store.DesiredService) { svc.EnvDirty = tc.dirty })
			putWebInEnvironment(t, db, true)
			if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/restart", "", nil); code != tc.want {
				t.Fatalf("restart = %d, want %d", code, tc.want)
			}
		})
	}
}

func TestProtectedCrashedAppCanRestart(t *testing.T) {
	rt, db, cookie := newEnvRestartRouter(t, true, false)
	cond := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "CrashLoopBackOff", Message: "exited 1", LastTransitionTime: time.Now()}
	if err := db.UpsertConditions(context.Background(), applicationControllerName("web"), []reconcile.Condition{cond}); err != nil {
		t.Fatal(err)
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/restart", "", nil); code != http.StatusOK {
		t.Fatalf("restart = %d, want 200", code)
	}
}

func TestProtectedStoppedAppCanStart(t *testing.T) {
	rt, db, cookie := newEnvRestartRouter(t, true, true)
	ctx := context.Background()
	if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/start", "", nil); code != http.StatusOK {
		t.Fatalf("start = %d, want 200", code)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Suspended {
		t.Fatalf("app still stopped: %+v, %v", svc, err)
	}
}

// A production environment held by the approval setting is not marked protected, and automatic
// restarts must not release its saved changes either.
func TestAutomaticRestartHeldByApprovalSetting(t *testing.T) {
	for _, dirty := range []bool{true, false} {
		t.Run(fmt.Sprintf("dirty=%v", dirty), func(t *testing.T) {
			ctx := context.Background()
			rt, db, _ := newEnvRestartRouter(t, false, dirty)
			if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_live", ProjectID: "proj_1", Name: "production", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetServiceEnvironment(ctx, "web", "env_live"); err != nil {
				t.Fatal(err)
			}
			rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
			enableRiskyProjects(t, rt, `["proj_1"]`)
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			reason, err := rt.restartSkipReason(ctx, *svc, time.Now(), store.AppScheduleActionRestart)
			if err != nil || strings.Contains(reason, "release saved changes") != dirty {
				t.Errorf("schedule: reason %q, err %v, dirty %v", reason, err, dirty)
			}
			outcome, err := rt.runAppRuleAction(ctx, alerting.ActionRestartApp, "web")
			if err != nil || strings.HasPrefix(outcome, "skipped") != dirty {
				t.Errorf("alert rule: outcome %q, err %v, dirty %v", outcome, err, dirty)
			}
		})
	}
}

// restartService is what the scheduler and the automatic actions call; only user requests are gated.
func TestProtectedInternalRestartIsNotGated(t *testing.T) {
	rt, db, _ := newEnvRestartRouter(t, true, true)
	if err := rt.restartService(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	if nonce, attempts, _ := rwRestarts(t, db); nonce == "" || attempts != 1 {
		t.Errorf("nonce %q, %d attempts, want one restart", nonce, attempts)
	}
}

func TestProjectAndBulkRestartInProtectedEnvironment(t *testing.T) {
	for _, dirty := range []bool{true, false} {
		t.Run(fmt.Sprintf("pending=%v", dirty), func(t *testing.T) {
			rt, db, cookie := newEnvRestartRouter(t, true, dirty)
			var project projectRestartResponse
			if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/restart?force=true", "", &project); code != http.StatusOK {
				t.Fatalf("project restart = %d", code)
			}
			if skipped := len(project.Skipped) == 1 && strings.Contains(project.Skipped[0].Reason, hintRestartReleasesChanges); skipped != dirty || (project.RestartedCount == 0) != dirty {
				t.Errorf("project restart = %+v, want skipped = %v", project, dirty)
			}
			_, bulk := bulkCall(t, rt, cookie, `{"action":"restart","names":["web"],"dry_run":false}`)
			if got := bulkStatuses(bulk)["web"]; (got == bulkStatusSkipped) != dirty {
				t.Errorf("bulk restart status = %q, want skipped = %v", got, dirty)
			}
			if nonce, _, _ := rwRestarts(t, db); (nonce == "") != dirty {
				t.Errorf("nonce = %q with pending = %v", nonce, dirty)
			}
		})
	}
}
