package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func postPreviewAction(t *testing.T, rt *Router, cookie *http.Cookie, pr int, action, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	path := "/api/v1/apps/web/previews/" + strconv.Itoa(pr) + "/" + action
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
	return rec
}

func TestRedeployPreview_GitUsesRecordedSHA(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("open: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	before := len(builder.calls)

	if rec := postPreviewAction(t, rt, cookie, 42, "redeploy", `{"sha":"other"}`); rec.Code != http.StatusConflict {
		t.Fatalf("mismatched sha: status = %d, want 409", rec.Code)
	}
	rec := postPreviewAction(t, rt, cookie, 42, "redeploy", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("redeploy: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rt.previewDeploys.Wait()
	if len(builder.calls) != before+1 {
		t.Fatalf("builder calls = %d, want %d", len(builder.calls), before+1)
	}
	row, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42)
	if err != nil || row.HeadSHA != "sha1" || row.Status != store.PreviewStatusActive {
		t.Fatalf("row = %+v, err = %v, want active at sha1", row, err)
	}
	if rec := postPreviewAction(t, rt, cookie, 99, "redeploy", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pr: status = %d, want 404", rec.Code)
	}
}

func TestRedeployPreview_HeldForkIs409(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", "mallory/web"))
	before := len(builder.calls)

	rec := postPreviewAction(t, rt, cookie, 42, "redeploy", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	rt.previewDeploys.Wait()
	if len(builder.calls) != before {
		t.Fatalf("held fork preview was built")
	}
}

func TestStopThenWakePreview(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main"))

	suspended := func() bool {
		svc, err := db.GetDesiredService(context.Background(), "web-pr-42")
		if err != nil {
			t.Fatalf("GetDesiredService() error = %v", err)
		}
		return svc.Suspended
	}
	for i := 0; i < 2; i++ {
		rec := postPreviewAction(t, rt, cookie, 42, "stop", "")
		if rec.Code != http.StatusOK || !suspended() {
			t.Fatalf("stop #%d: status = %d, suspended = %v", i, rec.Code, suspended())
		}
		var res previewEnvironmentResource
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.Stopped {
			t.Fatalf("stop #%d: resource = %+v, err = %v, want stopped", i, res, err)
		}
	}
	rec := postPreviewAction(t, rt, cookie, 42, "wake", "")
	if rec.Code != http.StatusOK || suspended() {
		t.Fatalf("wake: status = %d, suspended = %v", rec.Code, suspended())
	}
	if rec := postPreviewAction(t, rt, cookie, 99, "stop", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pr: status = %d, want 404", rec.Code)
	}
}

func TestWakePreview_HeldByVolumeWorkIs409(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main"))
	if rec := postPreviewAction(t, rt, cookie, 42, "stop", ""); rec.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	if err := db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: "avm_1", ServiceName: "web-pr-42", ToNodeID: "node_2", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rec := postPreviewAction(t, rt, cookie, 42, "wake", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "wait until it ends") {
		t.Errorf("wake: %d %s", rec.Code, rec.Body.String())
	}
	if svc, err := db.GetDesiredService(ctx, "web-pr-42"); err != nil || !svc.Suspended {
		t.Errorf("service = %+v, %v, want still stopped", svc, err)
	}
}

// The reason is saved while the container is still starting, so the answer must follow the container.
func TestPreviewReason_NotRunningNoteGoesOnceTheContainerRuns(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	runtime := &fakeExecAppRuntime{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return runtime, nil }
	sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main"))

	reason := func() string {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews", ""))
		var list []previewEnvironmentResource
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
			t.Fatalf("previews = %s, err = %v", rec.Body.String(), err)
		}
		return list[0].StatusReason
	}
	before := reason()
	rest, noted := strings.CutPrefix(before, previewNotRunningMessage)
	if !noted {
		t.Fatalf("reason while starting = %q", before)
	}
	runtime.inspectState = &docker.ContainerState{Running: true}
	if got := reason(); got != strings.TrimPrefix(rest, "; ") {
		t.Fatalf("reason while running = %q, want only the other notes of %q", got, before)
	}
}
