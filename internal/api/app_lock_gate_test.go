package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

type unreadableLockStore struct{ *store.DB }

func (unreadableLockStore) GetAppProtection(context.Context, string) (*store.AppProtection, error) {
	return nil, errors.New("disk gone")
}

func protectForTest(t *testing.T, db *store.DB, app string) {
	t.Helper()
	if err := db.SetAppProtection(context.Background(), app, "demo week", "tester"); err != nil {
		t.Fatal(err)
	}
}

// Every table entry goes through the real mux, so a renamed route or another wrapper fails here.
func TestLockedAppRoutesRefuse(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	protectForTest(t, db, "web")
	param := regexp.MustCompile(`\{[^}]+\}`)
	for pattern := range appLockRoutes {
		method, path, _ := strings.Cut(pattern, " ")
		path = param.ReplaceAllString(strings.Replace(path, "{name}", "web", 1), "x")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, `{}`))
		if rec.Code != http.StatusLocked || !strings.Contains(rec.Body.String(), "apps unprotect web") {
			t.Errorf("%s = %d %s, want 423 with the unlock command", pattern, rec.Code, rec.Body)
		}
	}
}

func TestLockedAppMoveRefuses(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	protectForTest(t, db, "web")
	r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/move", nil)
	_, err := rt.planMove(httptest.NewRecorder(), r, store.NodeMoveKindApp, "web", "", true)
	var refusal *moveRefusal
	if !errors.As(err, &refusal) || refusal.status != http.StatusLocked {
		t.Fatalf("planMove() = %v, want a 423 refusal", err)
	}
}

func TestLockedAppBackgroundPathsRefuse(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.deploySafety = db
	seedApp(t, db, "web")
	protectForTest(t, db, "web")
	// A saved freeze override must not open a protected app.
	ctx := withFreezeOverrideNote(context.Background(), "FreezeOverride: earlier")

	held, msg := rt.holdIfFrozen(ctx, "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !strings.HasPrefix(msg, "refused: app is protected: demo week") {
		t.Errorf("holdIfFrozen() = %v %q", held, msg)
	}
	if rows, err := db.ListHeldDeployAttempts(ctx); err != nil || len(rows) != 0 {
		t.Errorf("held attempts = %d, %v, want none so an unprotect replays nothing", len(rows), err)
	}
	if got := rt.executeBuildHook(ctx, store.BuildHook{ServiceName: "web"}, buildHookPayload{}); !strings.HasPrefix(got, "skipped: app is protected") {
		t.Errorf("executeBuildHook() = %q", got)
	}
	hr, _ := json.Marshal(deploy.HeldRequest{FreezeNote: "FreezeOverride: earlier"})
	queued := store.DeployAttempt{ServiceName: "web", Status: store.DeployAttemptStatusQueued, HeldRequest: string(hr)}
	if !rt.queuedFrozen(ctx, queued) {
		t.Error("a queued deploy of a protected app started")
	}
	if w := rt.waitFor(ctx, queued, nil); !strings.Contains(w.Reason, "apps unprotect web") {
		t.Errorf("wait reason = %q", w.Reason)
	}
	_, err := rt.approvalFreezeNote(ctx, store.DeployApproval{ServiceName: "web", FreezeOverride: "x"})
	var decision *deployApprovalDecisionError
	if !errors.As(err, &decision) || decision.status != http.StatusLocked {
		t.Errorf("approvalFreezeNote() = %v, want 423", err)
	}
	_, err = rt.executeConfirmedDeploy(ctx, store.DesiredService{Name: "web", Image: "img:v1"}, "img:v2", confirmedDeployOptions{})
	if refusal, ok := deployRefusal(err); !ok || !strings.Contains(refusal, "demo week") {
		t.Errorf("executeConfirmedDeploy() = %v", err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "img:v1" {
		t.Errorf("app after the refusals = %+v, %v", svc, err)
	}
}

func TestUnreadableLockRefusesPushForRetry(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.apps = unreadableLockStore{db}
	held, msg := rt.holdIfFrozen(context.Background(), "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !strings.HasPrefix(msg, freezeCheckFailedPrefix) {
		t.Fatalf("holdIfFrozen() = %v %q, want a refusal the poller retries", held, msg)
	}
}
