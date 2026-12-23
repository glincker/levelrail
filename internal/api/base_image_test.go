package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

type fixedBaseImages struct{ rows []store.BaseImage }

func (f *fixedBaseImages) Enabled(context.Context) bool { return true }
func (f *fixedBaseImages) List(context.Context, string) ([]store.BaseImage, error) {
	return f.rows, nil
}
func (f *fixedBaseImages) CheckApp(context.Context, string) error    { return nil }
func (f *fixedBaseImages) ScanPending(context.Context, string) error { return nil }

var _ BaseImageService = (*baseimage.Checker)(nil)

func TestBaseImageRebuild(t *testing.T) {
	rt, db, gb, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	const sha, image = "abc1234", "web:abc1234"
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image = image
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "built-1", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Image: image,
		CommitSHA: sha, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	row := store.BaseImage{App: "web", Image: image, AttemptID: "built-1", Ref: "alpine:3.20", Digest: "sha256:aa", LatestDigest: "sha256:aa"}
	fake := &fixedBaseImages{rows: []store.BaseImage{row}}
	rt.SetBaseImages(fake)

	post := func() (int, map[string]string) {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/base-image/rebuild", ""))
		out := map[string]string{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, out := post(); code != http.StatusConflict {
		t.Fatalf("without an update: %d %v", code, out)
	}
	fake.rows[0].LatestDigest = "sha256:bb"
	code, out := post()
	if code != http.StatusAccepted || out["deploy_id"] == "" {
		t.Fatalf("rebuild: %d %v", code, out)
	}
	if got := gb.awaitStart(t); got != out["deploy_id"] {
		t.Fatalf("started %q, want %q", got, out["deploy_id"])
	}
	if code, _ := post(); code != http.StatusConflict {
		t.Fatalf("second rebuild while running: %d", code)
	}
	gb.release <- struct{}{}
	awaitAttemptStatus(t, db, out["deploy_id"], store.DeployAttemptStatusSucceeded)

	var req deploy.Request
	rt.applyAppBuildSettings(replayContext(ctx, deploy.HeldRequest{ForceFresh: true}), "web", &req)
	if !req.NoCache || !req.PullBase {
		t.Fatalf("forced rebuild must skip cache and pull the base: %+v", req)
	}
}

func TestBulkBaseImageRebuild(t *testing.T) {
	rt, db, gb, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	bootstrapTestAdmin(t, db)
	const sha, image = "abc1234", "web:abc1234"
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Image = image
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	seedScheduledTaskApp(t, db, "hidden")
	hidden, err := db.GetDesiredService(ctx, "hidden")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "built-1", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Image: image,
		CommitSHA: sha, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	moved := func(app, image string) store.BaseImage {
		return store.BaseImage{App: app, Image: image, AttemptID: "built-1", Ref: "alpine:3.20", Digest: "sha256:aa", LatestDigest: "sha256:bb"}
	}
	rt.SetBaseImages(&fixedBaseImages{rows: []store.BaseImage{moved("web", image), moved("hidden", hidden.Image)}})

	user := storeUserWithAbilitiesForTest(t, db, "u@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	attachTestPolicy(t, db, "deny-hidden", "Deny", AbilityDeploy, "app:hidden", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)

	code, resp := bulkCall(t, rt, cookie, `{"action":"rebuild-base-image","dry_run":true}`)
	if code != http.StatusMultiStatus || len(resp.Results) != 1 || bulkStatuses(resp)["web"] != bulkStatusWouldRun {
		t.Fatalf("no selector must list only deployable apps: %d %+v", code, resp)
	}
	_, resp = bulkCall(t, rt, cookie, `{"action":"rebuild-base-image","names":["hidden"]}`)
	if bulkStatuses(resp)["hidden"] != bulkStatusDenied {
		t.Fatalf("named app without deploy: %+v", resp)
	}

	// With the rebuild slots taken the next one waits, and its app stays in line.
	for i := range 4 {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: fmt.Sprintf("slot-%d", i), ServiceName: fmt.Sprintf("other-%d", i), Source: store.DeployAttemptSourceManual,
			Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(), HeldRequest: `{"kind":"git","bulk_rebuild":true}`,
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, resp = bulkCall(t, rt, cookie, `{"action":"rebuild-base-image"}`)
	if bulkStatuses(resp)["web"] != bulkStatusOK {
		t.Fatalf("queue: %+v", resp)
	}
	queued, err := db.ListQueuedDeployAttempts(ctx)
	if err != nil || len(queued) != 1 || !isBulkRebuild(queued[0]) {
		t.Fatalf("queued = %+v, %v", queued, err)
	}
	if _, err := db.FinishRunningDeployAttempt(ctx, "slot-0", store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	rt.DrainDeployQueue(ctx)
	if got := gb.awaitStart(t); got != queued[0].ID {
		t.Fatalf("started %q, want %q", got, queued[0].ID)
	}
	gb.release <- struct{}{}
	awaitAttemptStatus(t, db, queued[0].ID, store.DeployAttemptStatusSucceeded)

	items := rt.baseImageAttentionItems(authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""), []string{AbilityRead})
	if len(items) != 1 || items[0].Params["count"] != "2" {
		t.Fatalf("attention: %+v", items)
	}
}

func TestQueuedBulkRebuildNeverOvertakes(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	queue := func(id, image string) {
		a := store.DeployAttempt{
			ID: id, ServiceName: "web", Source: store.DeployAttemptSourceManual, Image: image,
			Status: store.DeployAttemptStatusQueued, StartedAt: time.Now(),
			HeldRequest: fmt.Sprintf(`{"kind":"git","bulk_rebuild":true,"image":%q}`, image),
		}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id string) string {
		a, err := db.GetDeployAttempt(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.Status
	}

	// A rollback moved the app off the image the rebuild was queued for.
	queue("stale", "web:before-rollback")
	rt.DrainDeployQueue(ctx)
	if got := status("stale"); got != store.DeployAttemptStatusCanceled {
		t.Fatalf("after rollback: %s", got)
	}

	queue("waiting", svc.Image)
	rt.buildStartMu.Lock()
	blocked := rt.deployBlocker(ctx, "web")
	rt.buildStartMu.Unlock()
	if blocked {
		t.Fatal("a queued rebuild must not block a newer deploy")
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "newer", ServiceName: "web", Source: store.DeployAttemptSourceManual, Image: svc.Image,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	rt.DrainDeployQueue(ctx)
	if got := status("waiting"); got != store.DeployAttemptStatusSuperseded {
		t.Fatalf("after newer deploy: %s", got)
	}

	rt.deployMaxConcurrent = 3
	if rt.rebuildSlotsFull(ctx, "web", []string{"a"}) || !rt.rebuildSlotsFull(ctx, "web", []string{"a", "b"}) {
		t.Fatal("rebuilds must leave one deploy slot free")
	}
}
