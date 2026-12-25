package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

const (
	autoTestImage = "web:abc1234"
	autoTestPin   = "t-rollback/web:built-1"
)

type autoRebuildFixture struct {
	rt     *Router
	db     *store.DB
	gb     *gateBuilder
	bases  *fixedBaseImages
	scans  *supplychain.Service
	cookie *http.Cookie
	env    map[string]string
}

// newAutoRebuildFixture is an opted-in healthy app whose base image got a confirmed fix.
func newAutoRebuildFixture(t *testing.T) *autoRebuildFixture {
	t.Helper()
	ctx := context.Background()
	rt, db, gb, _ := newWebhookQueueRouter(t)
	WithDeployGate(db, deploysafety.BuiltinDefaults())(rt)
	WithPublishLocks(db)(rt)
	f := &autoRebuildFixture{rt: rt, db: db, gb: gb, cookie: loginTestSession(t, rt, db), env: map[string]string{}}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := f.env[k]; return v, ok })
	cfg := supplychain.ConfigFromEnv(func(string) (string, bool) { return "", false }, nil)
	cfg.Enabled = true
	f.scans = supplychain.New(cfg, supplychain.Deps{Store: supplychain.NewSQLStore(db), Resolver: scResolver{}, Runner: &scRunner{}, DataDir: t.TempDir(), Namespace: "lr"})
	rt.SetSupplyChain(f.scans)
	f.scan(t, true)

	f.setImage(t, "sha256:old")
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "built-1", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Image: autoTestImage, CommitSHA: "abc1234",
		Status: store.DeployAttemptStatusSucceeded, RolloutState: store.RolloutStateServing, StartedAt: time.Now().Add(-48 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveRollbackPin(ctx, store.RollbackPin{ServiceName: "web", DeployAttemptID: "built-1", Image: autoTestImage, ImageID: "sha256:old", PinRef: autoTestPin}); err != nil {
		t.Fatal(err)
	}
	counts := func(critical int) string {
		b, err := json.Marshal(supplychain.Counts{Critical: critical})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	f.bases = &fixedBaseImages{rows: []store.BaseImage{{
		App: "web", Image: autoTestImage, AttemptID: "built-1", Ref: "alpine:3.20", Digest: "sha256:aa",
		LatestDigest: "sha256:bb", ScannedDigest: "sha256:bb", OldCounts: counts(2), NewCounts: counts(0),
	}}}
	rt.SetBaseImages(f.bases)
	f.health(t, reconcile.ConditionTrue)
	if err := db.SetBaseImageAutoRebuild(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *autoRebuildFixture) scan(t *testing.T, on bool) {
	t.Helper()
	if _, err := f.scans.SaveSettings(context.Background(), "web", supplychain.SettingsPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
}

func (f *autoRebuildFixture) setImage(t *testing.T, id string) {
	t.Helper()
	svc, err := f.db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image, svc.ImageID, svc.ImageIDRef = autoTestImage, id, autoTestImage
	if err := f.db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
}

func (f *autoRebuildFixture) health(t *testing.T, s reconcile.ConditionStatus) {
	t.Helper()
	if err := f.db.UpsertConditions(context.Background(), applicationControllerName("web"), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: s, Reason: "Test", LastTransitionTime: time.Now()}}); err != nil {
		t.Fatal(err)
	}
}

func (f *autoRebuildFixture) tick(t *testing.T, at time.Time) store.BaseImageAutoRebuild {
	t.Helper()
	if err := f.rt.baseAutoTick(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	row, err := f.db.GetBaseImageAutoRebuild(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// rebuild runs one automatic rebuild up to the point where its release serves.
func (f *autoRebuildFixture) rebuild(t *testing.T, at time.Time) store.BaseImageAutoRebuild {
	t.Helper()
	row := f.tick(t, at)
	if row.Status != store.BaseRebuildRunning || row.RollbackAttemptID != "built-1" {
		t.Fatalf("start: %+v", row)
	}
	if got := f.gb.awaitStart(t); got != row.AttemptID {
		t.Fatalf("started %q, want %q", got, row.AttemptID)
	}
	f.gb.release <- struct{}{}
	awaitAttemptStatus(t, f.db, row.AttemptID, store.DeployAttemptStatusSucceeded)
	f.setImage(t, "sha256:new")
	if err := f.db.RecordRollout(context.Background(), "web", autoTestImage, store.RolloutStateServing, "sha256:new"); err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *autoRebuildFixture) status(t *testing.T) baseAutoResource {
	t.Helper()
	rec := serve(f.rt, authedRequest(t, f.cookie, http.MethodGet, "/api/v1/apps/web/base-image/auto-rebuild", ""))
	var out baseAutoResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	return out
}

func TestBaseImageAutoRebuildGates(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		want  string
		setup func(t *testing.T, f *autoRebuildFixture)
	}{
		"instance limit off": {baseAutoLimitOff, func(_ *testing.T, f *autoRebuildFixture) { f.env["APP_BASE_IMAGE_AUTO_REBUILD_MAX_PER_HOUR"] = "0" }},
		"scanning off":       {baseAutoScanOff, func(t *testing.T, f *autoRebuildFixture) { f.scan(t, false) }},
		"no proven fix":      {baseAutoNotSecurity, func(_ *testing.T, f *autoRebuildFixture) { f.bases.rows[0].NewCounts = f.bases.rows[0].OldCounts }},
		"no pinned image":    {baseAutoNoRollback, func(t *testing.T, f *autoRebuildFixture) { f.setImage(t, "sha256:other") }},
		"unhealthy app":      {baseAutoUnhealthy, func(t *testing.T, f *autoRebuildFixture) { f.health(t, reconcile.ConditionFalse) }},
		"closed window": {baseAutoWindow, func(t *testing.T, f *autoRebuildFixture) {
			cron := fmt.Sprintf("0 %d * * *", time.Now().UTC().Add(6*time.Hour).Hour())
			if err := f.db.SetImageAutoUpdateWindow(ctx, "web", cron, 30); err != nil {
				t.Fatal(err)
			}
		}},
		"deploy freeze": {baseAutoFrozen, func(t *testing.T, f *autoRebuildFixture) {
			scope := store.DeployFreezeScopeApp("web")
			if _, err := f.db.ReplaceDeployFreezeWindows(ctx, scope, []store.DeployFreezeWindow{{Scope: scope, Cron: "* * * * *", Duration: time.Hour}}); err != nil {
				t.Fatal(err)
			}
		}},
		"protected app": {baseAutoAppProtected, func(t *testing.T, f *autoRebuildFixture) {
			if err := f.db.SetAppProtection(ctx, "web", "keep", "u1"); err != nil {
				t.Fatal(err)
			}
		}},
		"publish lock": {baseAutoPublishLocked, func(t *testing.T, f *autoRebuildFixture) {
			if _, err := f.db.SetPublishLock(ctx, store.PublishLock{ServiceName: "web", LockedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}},
		"protected environment": {baseRebuildProtected, func(t *testing.T, f *autoRebuildFixture) { protectWebEnvironment(t, f.db) }},
		"recent rebuild": {baseAutoCooldown, func(t *testing.T, f *autoRebuildFixture) {
			if err := f.db.SaveBaseImageAutoRebuildRun(ctx, store.BaseImageAutoRebuild{AppName: "web", Status: store.BaseRebuildFailed, StartedAt: time.Now().Add(-2 * time.Hour)}); err != nil {
				t.Fatal(err)
			}
		}},
		"rolled back before": {baseAutoRolledBefore, func(t *testing.T, f *autoRebuildFixture) {
			if err := f.db.SaveBaseImageAutoRebuildRun(ctx, store.BaseImageAutoRebuild{
				AppName: "web", Status: store.BaseRebuildRolledBack, Target: "alpine:3.20@sha256:bb", StartedAt: time.Now().Add(-240 * time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
		}},
		"hourly limit": {baseAutoHourlyLimit, func(t *testing.T, f *autoRebuildFixture) {
			f.env["APP_BASE_IMAGE_AUTO_REBUILD_MAX_PER_HOUR"] = "1"
			if err := f.db.SetBaseImageAutoRebuild(ctx, "other", true); err != nil {
				t.Fatal(err)
			}
			if err := f.db.SaveBaseImageAutoRebuildRun(ctx, store.BaseImageAutoRebuild{AppName: "other", Status: store.BaseRebuildApplied, StartedAt: time.Now().Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAutoRebuildFixture(t)
			if got := f.status(t).Blocked; got != "" {
				t.Fatalf("fixture is blocked by %q", got)
			}
			tc.setup(t, f)
			got := f.status(t)
			if got.Blocked != tc.want || got.BlockedMessage == "" {
				t.Fatalf("blocked = %q %q, want %q", got.Blocked, got.BlockedMessage, tc.want)
			}
			f.tick(t, time.Now())
			if queued, err := f.db.ListQueuedDeployAttempts(ctx); err != nil || len(queued) != 0 {
				t.Fatalf("queued = %+v, %v", queued, err)
			}
			f.gb.assertNoStart(t)
		})
	}
}

func TestBaseImageAutoRebuildKeepsHealthyRelease(t *testing.T) {
	f := newAutoRebuildFixture(t)
	now := time.Now()
	f.rebuild(t, now)
	if row := f.tick(t, now.Add(time.Minute)); row.Status != store.BaseRebuildRunning || row.VerifyUntil.IsZero() {
		t.Fatalf("while verifying: %+v", row)
	}
	if row := f.tick(t, now.Add(20*time.Minute)); row.Status != store.BaseRebuildApplied {
		t.Fatalf("after the health check: %+v", row)
	}
}

func TestBaseImageAutoRebuildRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAutoRebuildFixture(t)
	now := time.Now()
	run := f.rebuild(t, now)
	f.health(t, reconcile.ConditionFalse)
	// Opting out meanwhile must not drop the safety net of a rebuild in flight.
	if err := f.db.SetBaseImageAutoRebuild(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	row := f.tick(t, now.Add(time.Minute))
	if row.Status != store.BaseRebuildRolledBack || row.Reason != baseRunUnhealthy {
		t.Fatalf("row: %+v", row)
	}
	svc, err := f.db.GetDesiredService(ctx, "web")
	if err != nil || svc.Image != autoTestPin {
		t.Fatalf("image = %q, %v", svc.Image, err)
	}
	if a := attemptStatus(t, f.db, run.AttemptID); a.Status != store.DeployAttemptStatusFailed {
		t.Fatalf("bad rebuild is still a rollback target: %+v", a)
	}
	if got := f.status(t).LastRun; got == nil || got.RollbackDeployID != "built-1" || got.Message == "" {
		t.Fatalf("last run: %+v", got)
	}
}

func TestBaseImageAutoRebuildNeverUndoesNewerDeploy(t *testing.T) {
	ctx := context.Background()
	f := newAutoRebuildFixture(t)
	now := time.Now()
	f.rebuild(t, now)
	if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "newer", ServiceName: "web", Source: store.DeployAttemptSourceManual, Image: autoTestImage,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	f.health(t, reconcile.ConditionFalse)
	if row := f.tick(t, now.Add(time.Minute)); row.Status != store.BaseRebuildSuperseded {
		t.Fatalf("row: %+v", row)
	}
	if svc, err := f.db.GetDesiredService(ctx, "web"); err != nil || svc.Image != autoTestImage {
		t.Fatalf("image = %q, %v", svc.Image, err)
	}
}

func TestBaseImageAutoRollbackWaitsForAStartingDeploy(t *testing.T) {
	ctx := context.Background()
	f := newAutoRebuildFixture(t)
	now := time.Now()
	f.rebuild(t, now)
	f.health(t, reconcile.ConditionFalse)
	starting := func(n int) {
		f.rt.buildStartMu.Lock()
		defer f.rt.buildStartMu.Unlock()
		f.rt.startingDeploys["web"] = n
	}
	// A push that is still fetching has no attempt row yet.
	starting(1)
	if row := f.tick(t, now.Add(time.Minute)); row.Status != store.BaseRebuildRunning {
		t.Fatalf("while a deploy starts: %+v", row)
	}
	if svc, err := f.db.GetDesiredService(ctx, "web"); err != nil || svc.Image != autoTestImage {
		t.Fatalf("rolled back under a starting deploy: %+v, %v", svc, err)
	}
	starting(0)
	if row := f.tick(t, now.Add(2*time.Minute)); row.Status != store.BaseRebuildRolledBack {
		t.Fatalf("after the deploy gave up: %+v", row)
	}
}

func TestBaseImageAutoRollbackIgnoresParkedDeploys(t *testing.T) {
	for _, status := range []string{store.DeployAttemptStatusHeld, store.DeployAttemptStatusAwaitingApproval} {
		t.Run(status, func(t *testing.T) {
			f := newAutoRebuildFixture(t)
			now := time.Now()
			f.rebuild(t, now)
			if err := f.db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
				ID: "parked", ServiceName: "web", Source: store.DeployAttemptSourceManual, Image: autoTestImage,
				Status: status, StartedAt: time.Now().Add(time.Second),
			}); err != nil {
				t.Fatal(err)
			}
			f.health(t, reconcile.ConditionFalse)
			if row := f.tick(t, now.Add(time.Minute)); row.Status != store.BaseRebuildRolledBack {
				t.Fatalf("row: %+v", row)
			}
		})
	}
}

func TestQueuedAutoRebuildRechecksAtStart(t *testing.T) {
	ctx := context.Background()
	for name, turnOff := range map[string]func(t *testing.T, f *autoRebuildFixture){
		"app opted out": func(t *testing.T, f *autoRebuildFixture) {
			if err := f.db.SetBaseImageAutoRebuild(ctx, "web", false); err != nil {
				t.Fatal(err)
			}
		},
		"instance limit set to 0": func(_ *testing.T, f *autoRebuildFixture) { f.env["APP_BASE_IMAGE_AUTO_REBUILD_MAX_PER_HOUR"] = "0" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newAutoRebuildFixture(t)
			if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{
				ID: "waiting", ServiceName: "web", Source: store.DeployAttemptSourceManual, Image: autoTestImage, Status: store.DeployAttemptStatusQueued,
				StartedAt: time.Now(), HeldRequest: fmt.Sprintf(`{"kind":"git","bulk_rebuild":true,"auto_rebuild":true,"image":%q}`, autoTestImage),
			}); err != nil {
				t.Fatal(err)
			}
			turnOff(t, f)
			f.rt.DrainDeployQueue(ctx)
			if a := attemptStatus(t, f.db, "waiting"); a.Status != store.DeployAttemptStatusCanceled {
				t.Fatalf("status = %s", a.Status)
			}
			f.gb.assertNoStart(t)
		})
	}
}

func TestSetBaseImageAutoRebuild(t *testing.T) {
	f := newAutoRebuildFixture(t)
	put := func(cookie *http.Cookie, body string) int {
		return serve(f.rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/base-image/auto-rebuild", body)).Code
	}
	for body, want := range map[string]int{
		`{}`: http.StatusBadRequest,
		`{"enabled":true,"window_cron":"0 3 * * *"}`:                     http.StatusBadRequest,
		`{"enabled":true,"window_cron":"nope","window_minutes":60}`:      http.StatusBadRequest,
		`{"enabled":true,"window_cron":"0 3 * * *","window_minutes":60}`: http.StatusOK,
	} {
		if got := put(f.cookie, body); got != want {
			t.Errorf("%s = %d, want %d", body, got, want)
		}
	}
	if got := f.status(t); !got.Enabled || got.WindowCron != "0 3 * * *" || got.WindowMinutes != 60 {
		t.Fatalf("saved: %+v", got)
	}

	user := storeUserWithAbilitiesForTest(t, f.db, "u@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	attachTestPolicy(t, f.db, "deny-web", "Deny", AbilityDeploy, "app:web", store.PrincipalTypeUser, user.ID)
	if got := put(sessionCookieForTest(t, f.rt, user.ID), `{"enabled":false}`); got != http.StatusForbidden {
		t.Fatalf("explicit deny = %d", got)
	}
}

func protectWebEnvironment(t *testing.T, db *store.DB) {
	t.Helper()
	ctx, at := context.Background(), time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env-prod"); err != nil {
		t.Fatal(err)
	}
}
