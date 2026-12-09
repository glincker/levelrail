package api

import (
	"context"
	"encoding/json"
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
