package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// newStoppedEnvRouter is newEnvRestartRouter with web stopped, plus the session of a member without root.
func newStoppedEnvRouter(t *testing.T, protected, dirty bool) (rt *Router, db *store.DB, root, member *http.Cookie) {
	t.Helper()
	rt, db, root = newEnvRestartRouter(t, protected, dirty)
	if err := db.UpdateServiceSuspended(context.Background(), "web", true); err != nil {
		t.Fatal(err)
	}
	u := storeUserWithAbilitiesForTest(t, db, "starter@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	return rt, db, root, sessionCookieForTest(t, rt, u.ID)
}

func startTestStopped(t *testing.T, db *store.DB) bool {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return svc.Suspended
}

func startReleaseAudits(t *testing.T, db *store.DB) int {
	t.Helper()
	entries, err := db.ListAuditEntries(context.Background(), 200, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Action == auditStartReleasedChanges {
			n++
		}
	}
	return n
}

func TestStartWithSavedChanges(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		protected, dirty, root bool
		want                   int
		wantReleased           bool
	}{
		{"protected, pending, member", true, true, false, http.StatusConflict, false},
		{"protected, pending, root", true, true, true, http.StatusOK, true},
		{"protected, nothing pending, member", true, false, false, http.StatusOK, false},
		{"protected, nothing pending, root", true, false, true, http.StatusOK, false},
		{"normal, pending, member", false, true, false, http.StatusOK, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, root, cookie := newStoppedEnvRouter(t, tc.protected, tc.dirty)
			if tc.root {
				cookie = root
			}
			rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/start", ""))
			if rec.Code != tc.want {
				t.Fatalf("start = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			if stopped := startTestStopped(t, db); stopped != (tc.want != http.StatusOK) {
				t.Errorf("stopped = %v after a %d", stopped, rec.Code)
			}
			if tc.want == http.StatusConflict && !strings.Contains(rec.Body.String(), "ask an administrator to start it") {
				t.Errorf("refusal %s names no way forward", rec.Body.String())
			}
			var got releasedStartResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.ReleasedSavedChanges != tc.wantReleased || (startReleaseAudits(t, db) == 1) != tc.wantReleased {
				t.Errorf("released = %v with %d audit entries, want %v", got.ReleasedSavedChanges, startReleaseAudits(t, db), tc.wantReleased)
			}
		})
	}
}

func TestStartUnreadablePendingStateRefusesMember(t *testing.T) {
	rt, db, _, member := newStoppedEnvRouter(t, true, false)
	rt.apps = unreadableAppliedStore{db}
	rec := serve(rt, authedRequest(t, member, http.MethodPost, "/api/v1/apps/web/start", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), msgStartPendingUnknown) || !startTestStopped(t, db) {
		t.Fatalf("got %d %s, want 409 saying the state is unknown", rec.Code, rec.Body.String())
	}
}

// Without a snapshot only the env latch shows a pending change, so a start of a running app must not clear it.
func TestStartOfRunningAppKeepsChangesPending(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	saveWeb(t, db, func(svc *store.DesiredService) { svc.EnvDirty = true })
	putWebInEnvironment(t, db, true)
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/start", "", nil); code != http.StatusOK {
		t.Fatalf("start = %d", code)
	}
	_, _ = bulkCall(t, rt, cookie, `{"action":"start","names":["web"],"dry_run":false}`)
	var project projectLifecycleResult
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/start", "", &project); code != http.StatusOK || len(project.ReleasedApps) != 0 {
		t.Fatalf("project start = %d %+v", code, project)
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if !svc.EnvDirty || startReleaseAudits(t, db) != 0 {
		t.Errorf("env latch = %v, %d release audits, want the change still pending", svc.EnvDirty, startReleaseAudits(t, db))
	}
}

func TestProjectAndBulkStartWithSavedChanges(t *testing.T) {
	for _, isRoot := range []bool{false, true} {
		name := "member"
		if isRoot {
			name = "root"
		}
		t.Run(name, func(t *testing.T) {
			rt, db, cookie, member := newStoppedEnvRouter(t, true, true)
			if !isRoot {
				cookie = member
			}
			var project projectLifecycleResult
			if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/start", "", &project); code != http.StatusOK {
				t.Fatalf("project start = %d", code)
			}
			skipped := len(project.SkippedApps) == 1 && strings.Contains(project.SkippedApps[0].Reason, hintStartReleasesChanges)
			if skipped == isRoot || slices.Contains(project.ReleasedApps, "web") != isRoot || startTestStopped(t, db) == isRoot {
				t.Errorf("project start = %+v, stopped = %v", project, startTestStopped(t, db))
			}

			if err := db.UpdateServiceSuspended(context.Background(), "web", true); err != nil {
				t.Fatal(err)
			}
			want, wantDry := bulkStatusSkipped, bulkStatusSkipped
			if isRoot {
				want, wantDry = bulkStatusOK, bulkStatusWouldRun
			}
			_, dry := bulkCall(t, rt, cookie, `{"action":"start","names":["web"],"dry_run":true}`)
			if got := bulkStatuses(dry)["web"]; got != wantDry || !startTestStopped(t, db) {
				t.Errorf("bulk dry run = %q, want %q and a stopped app", got, wantDry)
			}
			_, bulk := bulkCall(t, rt, cookie, `{"action":"start","names":["web"],"dry_run":false}`)
			if got := bulkStatuses(bulk)["web"]; got != want || startTestStopped(t, db) == isRoot {
				t.Errorf("bulk start = %q, stopped = %v, want %q", got, startTestStopped(t, db), want)
			}
			if n := startReleaseAudits(t, db); (n == 2) != isRoot {
				t.Errorf("%d release audits", n)
			}
		})
	}
}

// Nobody stands behind a wake or a schedule, so neither may release saved changes.
func TestWakeAndScheduleHoldSavedChanges(t *testing.T) {
	for _, dirty := range []bool{true, false} {
		rt, db, root, _ := newStoppedEnvRouter(t, false, dirty)
		ctx := context.Background()
		// Held by the approval setting: a protected environment skips schedules anyway.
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
		if reason, err := rt.restartSkipReason(ctx, *svc, time.Now(), store.AppScheduleActionStart); err != nil || strings.Contains(reason, holdChangesPending) != dirty {
			t.Errorf("scheduled start: %q, %v with pending = %v", reason, err, dirty)
		}
		running := *svc
		running.Suspended = false
		if reason, err := rt.restartSkipReason(ctx, running, time.Now(), store.AppScheduleActionStop); err != nil || strings.Contains(reason, "wait for approval") != dirty {
			t.Errorf("scheduled stop: %q, %v with pending = %v", reason, err, dirty)
		}

		if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAppSleeping(ctx, "web", true, time.Now()); err != nil {
			t.Fatal(err)
		}
		rec := serve(rt, authedRequest(t, root, http.MethodPost, "/api/v1/apps/web/sleep/wake", ""))
		if (rec.Code == http.StatusConflict) != dirty || startTestStopped(t, db) != dirty {
			t.Errorf("wake = %d %s, stopped = %v with pending = %v", rec.Code, rec.Body.String(), startTestStopped(t, db), dirty)
		}
		if a, err := db.GetAppSleep(ctx, "web"); err != nil || a.Sleeping != dirty {
			t.Errorf("sleeping = %v, %v with pending = %v", a.Sleeping, err, dirty)
		}
	}
}

// A deliberate stop outlives an approved deploy, and only root starts an app whose saved changes are not live.
func TestApprovedDeployKeepsAppStopped(t *testing.T) {
	for _, dirty := range []bool{true, false} {
		rt, db, root, member := newStoppedEnvRouter(t, true, dirty)
		grantApprovalStepUp(t, rt, member, "web")
		id := requestPendingApproval(t, rt, root)
		rec := serve(rt, authedRequest(t, member, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
		if rec.Code != http.StatusOK || !startTestStopped(t, db) {
			t.Fatalf("approve = %d %s, stopped = %v, want 200 and a stopped app", rec.Code, rec.Body.String(), startTestStopped(t, db))
		}
		want := http.StatusOK
		if dirty {
			want = http.StatusConflict
		}
		if rec := serve(rt, authedRequest(t, member, http.MethodPost, "/api/v1/apps/web/start", "")); rec.Code != want {
			t.Errorf("pending = %v: member start = %d %s, want %d", dirty, rec.Code, rec.Body.String(), want)
		}
		if rec := serve(rt, authedRequest(t, root, http.MethodPost, "/api/v1/apps/web/start", "")); rec.Code != http.StatusOK || startTestStopped(t, db) {
			t.Errorf("pending = %v: root start = %d %s", dirty, rec.Code, rec.Body.String())
		}
	}
}

func TestHeldWakeIsShownAndRecordedOnce(t *testing.T) {
	rt, db, root, _ := newStoppedEnvRouter(t, true, true)
	rt.wakeToken = "tok"
	ctx := context.Background()
	if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "web", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		rec := wakeHook(rt, "web", "/")
		if body := rec.Body.String(); rec.Code != http.StatusServiceUnavailable || strings.Contains(body, "wake") || strings.Contains(body, "approval") {
			t.Fatalf("visitor got %d %q, want a neutral 503", rec.Code, body)
		}
	}
	events, err := db.ListSleepEvents(ctx, "web", time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, e := range events {
		if e.Kind == store.SleepEventWakeFailed {
			failed++
		}
	}
	if failed != 1 || !startTestStopped(t, db) {
		t.Errorf("%d failed wakes for one hold, stopped = %v", failed, startTestStopped(t, db))
	}
	var got appSleepResource
	if code := tlJSON(t, rt, root, http.MethodGet, "/api/v1/apps/web/sleep", "", &got); code != http.StatusOK || got.WakeHold == nil || got.WakeHold.Code != holdChangesPending || got.WakeHold.Detail == "" {
		t.Errorf("sleep = %d with hold %+v", code, got.WakeHold)
	}
	if err := db.UpdateServiceSuspended(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	var up appSleepResource
	if code := tlJSON(t, rt, root, http.MethodGet, "/api/v1/apps/web/sleep", "", &up); code != http.StatusOK || up.WakeHold != nil {
		t.Errorf("a started app still shows hold %+v (%d)", up.WakeHold, code)
	}
}

// A change saved while a start waits for the app lock must be seen by that start.
func TestStartSeesChangeSavedUnderLock(t *testing.T) {
	for _, tc := range []struct{ name, path, body string }{
		{"app", "/api/v1/apps/web/start", ""},
		{"project", "/api/v1/projects/proj_1/start", ""},
		{"bulk", "/api/v1/apps/bulk", `{"action":"start","names":["web"],"dry_run":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, member := newStoppedEnvRouter(t, true, false)
			req := authedRequest(t, member, http.MethodPost, tc.path, tc.body)
			unlock := lockAppName("web")
			defer unlock()
			done := make(chan struct{})
			go func() {
				defer close(done)
				serve(rt, req)
			}()
			select {
			case <-done:
				t.Fatal("the start did not wait for the app lock")
			case <-time.After(200 * time.Millisecond):
			}
			saveWeb(t, db, func(svc *store.DesiredService) { svc.Env = map[string]string{"A": "2"} })
			unlock()
			<-done
			if !startTestStopped(t, db) {
				t.Error("the start released a change it never checked")
			}
		})
	}
}

// Without a snapshot only the env latch shows the change, and a restart of a stopped app applies nothing.
func TestRestartOfStoppedAppKeepsStartHeld(t *testing.T) {
	rt, db, root := newTimelineRouter(t)
	saveWeb(t, db, func(svc *store.DesiredService) { svc.EnvDirty = true })
	putWebInEnvironment(t, db, true)
	if err := db.UpdateServiceSuspended(context.Background(), "web", true); err != nil {
		t.Fatal(err)
	}
	u := storeUserWithAbilitiesForTest(t, db, "starter@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	member := sessionCookieForTest(t, rt, u.ID)
	start := func(after string) {
		t.Helper()
		rec := serve(rt, authedRequest(t, member, http.MethodPost, "/api/v1/apps/web/start", ""))
		if rec.Code != http.StatusConflict || !startTestStopped(t, db) {
			t.Errorf("start after %s = %d %s, want 409", after, rec.Code, rec.Body.String())
		}
	}
	_, bulk := bulkCall(t, rt, root, `{"action":"restart","names":["web"],"dry_run":false}`)
	if got := bulkStatuses(bulk)["web"]; got != bulkStatusOK {
		t.Fatalf("bulk restart = %q", got)
	}
	start("a bulk restart")
	if code := tlJSON(t, rt, root, http.MethodPost, "/api/v1/projects/proj_1/restart", "", nil); code != http.StatusOK {
		t.Fatalf("project restart = %d", code)
	}
	start("a project restart")
}
