package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	promoteStagingPath = "/api/v1/apps/web-staging/promote"
	bulkPromotePath    = "/api/v1/projects/proj_1/environments/promote"
)

func inTwoHours() string { return time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339) }

func scheduledPromotionRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	WithDeploySafety(db, nil)(rt)
	WithPublishLocks(db)(rt)
	return rt, db, loginTestSession(t, rt, db)
}

// scheduleStagingPromotion schedules web-staging into production and returns the stored row.
func scheduleStagingPromotion(t *testing.T, rt *Router, db *store.DB, c *http.Cookie, extra string) store.ScheduledDeploy {
	t.Helper()
	rec := bulkPromoteRequest(t, rt, c, http.MethodPost, promoteStagingPath, `{"to":"env_prod","confirm":true,"run_at":"`+inTwoHours()+`"`+extra+`}`)
	var out deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Scheduled == nil {
		t.Fatalf("schedule = %d %s", rec.Code, rec.Body.String())
	}
	d, err := db.GetScheduledDeploy(context.Background(), out.Scheduled.ServiceName, out.Scheduled.ID)
	if err != nil {
		t.Fatal(err)
	}
	return *d
}

func imageOf(t *testing.T, db *store.DB, app string) string {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	return svc.Image
}

func setAppImage(t *testing.T, db *store.DB, app, image string, env map[string]string) {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), app)
	if err == nil {
		svc.Image, svc.Env = image, env
		err = db.SaveDesiredService(context.Background(), *svc)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSchedulePromotionRefusals(t *testing.T) {
	ctx := context.Background()
	at := inTwoHours()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, db *store.DB)
		body  string
		want  int
	}{
		{"past", nil, `{"to":"env_prod","confirm":true,"run_at":"2020-01-01T00:00:00Z"}`, http.StatusBadRequest},
		{"force", nil, `{"to":"env_prod","confirm":true,"force":true,"run_at":"` + at + `"}`, http.StatusBadRequest},
		{"override soak", nil, `{"to":"env_prod","confirm":true,"override_soak":true,"run_at":"` + at + `"}`, http.StatusBadRequest},
		{"override freeze", nil, `{"to":"env_prod","confirm":true,"override_freeze":true,"override_reason":"x","run_at":"` + at + `"}`, http.StatusBadRequest},
		{"not confirmed", nil, `{"to":"env_prod","run_at":"` + at + `"}`, http.StatusConflict},
		{"publish lock", func(t *testing.T, db *store.DB) {
			if _, err := db.SetPublishLock(ctx, store.PublishLock{ServiceName: "web-prod", Reason: "launch", LockedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}, "", http.StatusConflict},
		{"freeze at that time", func(t *testing.T, db *store.DB) { freezeApp(t, db, "web-prod") }, "", http.StatusLocked},
		{"protected app", func(t *testing.T, db *store.DB) {
			if err := db.SetAppProtection(ctx, "web-prod", "do not touch", "dana"); err != nil {
				t.Fatal(err)
			}
		}, "", http.StatusLocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := scheduledPromotionRouter(t)
			seedPromotionFixture(t, db)
			if tc.setup != nil {
				tc.setup(t, db)
			}
			body := tc.body
			if body == "" {
				body = `{"to":"env_prod","confirm":true,"run_at":"` + at + `"}`
			}
			rec := bulkPromoteRequest(t, rt, cookie, http.MethodPost, promoteStagingPath, body)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			rows, err := db.ListScheduledDeploys(ctx, "", nil, 0)
			if err != nil || len(rows) != 0 {
				t.Errorf("rows = %+v, %v; want none", rows, err)
			}
		})
	}
}

func TestScheduledPromotionRunsPinnedRelease(t *testing.T) {
	rt, db, cookie := scheduledPromotionRouter(t)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	setAppImage(t, db, "web-staging", "levelrail/web:2", map[string]string{"NEW_KEY": "from-request"})
	d := scheduleStagingPromotion(t, rt, db, cookie, `,"include_env":true`)
	if d.ServiceName != "web-prod" || d.SourceApp != "web-staging" || imageOf(t, db, "web-prod") != "levelrail/web:1" {
		t.Fatalf("scheduling must only store the row: %+v, target runs %s", d, imageOf(t, db, "web-prod"))
	}
	rec := bulkPromoteRequest(t, rt, cookie, http.MethodGet, "/api/v1/apps/web-prod/scheduled-deploys", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source_app":"web-staging"`) || strings.Contains(rec.Body.String(), "from-request") {
		t.Fatalf("list = %d %s; want the source app and no env value", rec.Code, rec.Body.String())
	}

	// The source moves on; the scheduled promotion must not.
	setAppImage(t, db, "web-staging", "levelrail/web:3", map[string]string{"NEW_KEY": "later"})
	out, err := rt.ExecuteScheduledDeploy(ctx, d)
	if err != nil || out.ApprovalID != "" {
		t.Fatalf("run = %+v, %v", out, err)
	}
	target, err := db.GetDesiredService(ctx, "web-prod")
	if err != nil || target.Image != "levelrail/web:2" || target.Env["NEW_KEY"] != "from-request" {
		t.Errorf("target = %s %v, %v; want the image and env seen when it was scheduled", target.Image, target.Env, err)
	}
	attempts, err := db.ListDeployAttempts(ctx, "web-prod")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range attempts {
		if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
			t.Fatal(err)
		}
	}
	if out, err = rt.ExecuteScheduledDeploy(ctx, d); err != nil || !strings.Contains(out.Message, "already running") {
		t.Errorf("second run = %+v, %v; want a no-op", out, err)
	}
}

func TestScheduledPromotionRunGates(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, rt *Router, db *store.DB, d *store.ScheduledDeploy)
		want  string
	}{
		{"requester gone", func(_ *testing.T, _ *Router, _ *store.DB, d *store.ScheduledDeploy) { d.CreatedBy = "user_gone" }, "deploy access"},
		{"requester unknown", func(_ *testing.T, _ *Router, _ *store.DB, d *store.ScheduledDeploy) {
			d.CreatedByType, d.CreatedBy = "", ""
		}, "deploy access"},
		{"requester lost deploy", func(t *testing.T, _ *Router, db *store.DB, d *store.ScheduledDeploy) {
			u := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
			d.CreatedByType, d.CreatedBy = store.PrincipalTypeUser, u.ID
		}, "deploy access"},
		{"publish lock", func(t *testing.T, _ *Router, db *store.DB, _ *store.ScheduledDeploy) {
			if _, err := db.SetPublishLock(ctx, store.PublishLock{ServiceName: "web-prod", Reason: "launch", LockedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}, "locked"},
		{"freeze", func(t *testing.T, _ *Router, db *store.DB, _ *store.ScheduledDeploy) { freezeApp(t, db, "web-prod") }, "freeze"},
		{"target moved", func(t *testing.T, _ *Router, db *store.DB, _ *store.ScheduledDeploy) {
			if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_other", ProjectID: "proj_1", Name: "other", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetServiceEnvironment(ctx, "web-prod", "env_other"); err != nil {
				t.Fatal(err)
			}
		}, "different environment"},
		{"source gone", func(_ *testing.T, _ *Router, _ *store.DB, d *store.ScheduledDeploy) { d.SourceApp = "missing" }, "no longer exists"},
		{"source deploy failed", func(t *testing.T, _ *Router, db *store.DB, _ *store.ScheduledDeploy) {
			if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "bad", ServiceName: "web-staging", Image: "levelrail/web:3", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if err := db.FinishDeployAttempt(ctx, "bad", store.DeployAttemptStatusFailed, time.Now(), "boom"); err != nil {
				t.Fatal(err)
			}
		}, "last deploy failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := scheduledPromotionRouter(t)
			seedPromotionFixture(t, db)
			d := scheduleStagingPromotion(t, rt, db, cookie, "")
			tc.setup(t, rt, db, &d)
			if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
			if got := imageOf(t, db, "web-prod"); got != "levelrail/web:1" {
				t.Errorf("target runs %s, want it untouched", got)
			}
		})
	}
}

func TestScheduledBulkPromotionAsksForOneApprovalBatch(t *testing.T) {
	rt, db, cookie := scheduledPromotionRouter(t)
	ctx := context.Background()
	seedBulkPromoteFixture(t, db)
	rec := bulkPromoteRequest(t, rt, cookie, http.MethodPost, bulkPromotePath, `{"from":"env_stg","to":"env_prod","confirm":true,"run_at":"`+inTwoHours()+`"}`)
	var out environmentPromoteResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("schedule = %d %s", rec.Code, rec.Body.String())
	}
	if out.Scheduled != 1 || out.Pending != 0 || out.BatchID == "" || out.Apps[0].Status != bulkPromoteScheduled {
		t.Fatalf("result = %+v", out)
	}
	if pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, ""); err != nil || len(pending) != 0 {
		t.Fatalf("approvals before the run = %+v, %v; want none", pending, err)
	}
	d, err := db.GetScheduledDeploy(ctx, "web-production", out.Apps[0].ScheduledDeployID)
	if err != nil {
		t.Fatal(err)
	}
	run, err := rt.ExecuteScheduledDeploy(ctx, *d)
	if err != nil || run.ApprovalID == "" {
		t.Fatalf("run = %+v, %v; want an approval request", run, err)
	}
	a, err := db.GetDeployApproval(ctx, run.ApprovalID)
	if err != nil || a.BatchID != out.BatchID || a.RequestedBy != d.CreatedBy || a.Image != "levelrail/web:2" || a.Action != store.DeployApprovalActionPromote {
		t.Errorf("approval = %+v, %v; want it in the batch and attributed to the requester", a, err)
	}
	if got := imageOf(t, db, "web-production"); got != "levelrail/web:1" {
		t.Errorf("target runs %s before approval", got)
	}
}

func TestScheduledPromotionCountsAgainstTheAgentCap(t *testing.T) {
	rt, db, _, agentID, token := deployCapFixture(t, store.AgentOnExceedHold)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	rec, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	d := store.ScheduledDeploy{ID: "sdep_1", ServiceName: "web-prod", SourceApp: "web-staging", Kind: store.ScheduledDeployKindPromote,
		Image: "levelrail/web:2", EnvironmentID: "env_prod", RunAt: time.Now(), CreatedAt: time.Now().Add(-48 * time.Hour),
		CreatedByType: store.PrincipalTypeToken, CreatedBy: rec.ID, CreatedByName: rec.Name}

	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), "daily cap of 1") {
		t.Fatalf("over cap err = %v", err)
	}
	if err := db.SetAgentProductionApproval(ctx, agentID, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentBudget(ctx, agentID, 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), "deploy access") {
		t.Fatalf("no production reach err = %v", err)
	}
	if err := db.SetAgentProductionApproval(ctx, agentID, "second-admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err != nil {
		t.Fatalf("under cap: %v", err)
	}
	b, err := db.GetAgentBudget(ctx, agentID, agentBudgetDay(time.Now()))
	if err != nil || b.UsedDeploys != 2 || imageOf(t, db, "web-prod") != "levelrail/web:2" {
		t.Errorf("used = %d, %v, image %s; want the run counted once", b.UsedDeploys, err, imageOf(t, db, "web-prod"))
	}
}

func TestScheduledPromotionSoakCountsOnlyForTheScheduledImage(t *testing.T) {
	t.Setenv("APP_PROMOTE_MIN_HEALTHY_DURATION", "1h")
	rt, db, cookie := scheduledPromotionRouter(t)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	d := scheduleStagingPromotion(t, rt, db, cookie, "")
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), "has not been healthy") {
		t.Fatalf("same image err = %v, want the healthy time refusal", err)
	}
	setAppImage(t, db, "web-staging", "levelrail/web:3", nil)
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), msgScheduledPromoteImage) {
		t.Fatalf("source moved on err = %v, want %q", err, msgScheduledPromoteImage)
	}
	if got := imageOf(t, db, "web-prod"); got != "levelrail/web:1" {
		t.Errorf("target runs %s, want it untouched", got)
	}
}
