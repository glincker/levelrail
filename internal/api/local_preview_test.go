package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type localPreviewEnv struct {
	rt     *Router
	db     *store.DB
	b      *sequencedBuilder
	cookie *http.Cookie
	hash   string
}

func newLocalPreviewEnv(t *testing.T) *localPreviewEnv {
	t.Helper()
	db := openTestDB(t)
	b := &sequencedBuilder{db: db, tag: "web:preview"}
	rt := NewRouter(nil, testBrand(), db, WithBuilder(b), WithDataDir(t.TempDir()))
	seedWebApp(t, db)
	e := &localPreviewEnv{rt: rt, db: db, b: b, cookie: loginTestSession(t, rt, db)}
	rec := postUpload(rt, e.cookie, uploadArchive(t, map[string]string{"Dockerfile": "FROM scratch"}))
	var up sourceUploadResource
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil || up.Hash == "" {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	e.hash = up.Hash
	return e
}

func (e *localPreviewEnv) send(t *testing.T, name string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/web/branch-deploys/local",
		`{"name":"`+name+`","upload_hash":"`+e.hash+`","build":{"type":"dockerfile"}}`))
	e.rt.previewDeploys.Wait()
	return rec
}

func TestLocalPreview_RunsBesideTheApp(t *testing.T) {
	e := newLocalPreviewEnv(t)
	ctx := context.Background()
	before, err := e.db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	// The app has no git source at all, only the uploaded folder.
	if rec := e.send(t, "dana/try"); rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/web/branch-deploys", ""))
	var got branchDeploysResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Deploys) != 1 {
		t.Fatalf("list = %s, %v", rec.Body.String(), err)
	}
	d := got.Deploys[0]
	if d.Status != store.BranchDeployActive || d.Source != "local" || d.Branch != "dana/try" || d.HeadSHA != e.hash[:40] || !strings.HasPrefix(d.HeadMessage, "Sent by ") {
		t.Fatalf("deploy = %+v", d)
	}
	if len(e.b.calls) != 1 || e.b.calls[0].ServiceName != d.DeployAppID || e.b.calls[0].ServiceName == "web" {
		t.Fatalf("builds = %+v", e.b.calls)
	}
	after, err := e.db.GetDesiredService(ctx, "web")
	if err != nil || after.Image != before.Image {
		t.Fatalf("the app changed: %+v, %v", after, err)
	}
	// A second send updates the same preview.
	if rec := e.send(t, "dana/try"); rec.Code != http.StatusAccepted {
		t.Fatalf("second send = %d %s", rec.Code, rec.Body.String())
	}
	if rows, _ := e.db.ListBranchDeploysByApp(ctx, "web"); len(rows) != 1 {
		t.Fatalf("rows = %+v, want one", rows)
	}
}

func TestLocalPreview_Refusals(t *testing.T) {
	slug := branchSlug("web", localPreviewPrefix+"try")
	for _, tc := range []struct {
		name string
		prep func(t *testing.T, e *localPreviewEnv)
		want string
	}{
		{"signed commits required", func(t *testing.T, e *localPreviewEnv) {
			if err := e.db.SaveCommitSigning(context.Background(), store.CommitSigning{AppName: "web", Required: true}); err != nil {
				t.Fatal(err)
			}
		}, "signed commits"},
		{"protected environment", func(t *testing.T, e *localPreviewEnv) { seedProtectedDeployFixture(t, e.db) }, "folder previews are not allowed"},
		{"production needs a second approval", func(t *testing.T, e *localPreviewEnv) { seedSecondApprovalFixture(t, e.rt, e.db) }, "folder previews are not allowed"},
		{"slug held by a git branch", func(t *testing.T, e *localPreviewEnv) {
			row := store.BranchDeploy{ID: "bd_1", AppName: "web", Branch: slug, Slug: slug, DeployAppID: "web-br-" + slug, Status: store.BranchDeployActive, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}
			if err := e.db.SaveBranchDeploy(context.Background(), row); err != nil {
				t.Fatal(err)
			}
		}, "another preview"},
		{"name of an existing app", func(t *testing.T, e *localPreviewEnv) { seedApp(t, e.db, "web-br-"+slug) }, "already an app"},
		{"unknown upload", func(_ *testing.T, e *localPreviewEnv) { e.hash = strings.Repeat("a", 64) }, "upload not found"},
		{"busy", func(t *testing.T, _ *localPreviewEnv) { t.Cleanup(lockBranchDeploy("web", slug)) }, "still being changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newLocalPreviewEnv(t)
			tc.prep(t, e)
			rec := e.send(t, "try")
			if rec.Code < http.StatusBadRequest || rec.Code >= http.StatusInternalServerError || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d %s, want a refusal with %q", rec.Code, rec.Body.String(), tc.want)
			}
			if len(e.b.calls) != 0 {
				t.Fatalf("built %d times", len(e.b.calls))
			}
		})
	}
}

// A failed or still building preview has no service row, yet its removal deletes what runs under its name.
func TestBranchDeployName_RefusedForNewApps(t *testing.T) {
	e := newLocalPreviewEnv(t)
	ctx := context.Background()
	const taken = "web-br-try"
	if err := e.db.SaveBranchDeploy(ctx, store.BranchDeploy{ID: "bd_1", AppName: "web", Branch: "try", Slug: "try", DeployAppID: taken, Status: store.BranchDeployFailed, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path, body string }{
		{"app", "/api/v1/apps", `{"name":"` + taken + `","image":"nginx:1.27","port":80}`},
		{"static site", "/api/v1/static-sites", `{"name":"` + taken + `"}`},
		{"compose stack", "/api/v1/apps/" + taken + "/compose", "services:\n  api:\n    image: nginx:1.27\n"},
		{"multi-service app", "/api/v1/apps/" + taken + "/deploy-spec", deploySpecSecretBody("", "api")},
	} {
		rec := httptest.NewRecorder()
		e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodPost, tc.path, tc.body))
		if rec.Code != http.StatusConflict {
			t.Errorf("new %s = %d %s, want 409", tc.name, rec.Code, rec.Body.String())
		}
	}
	if err := e.rt.claimFanoutName(ctx, "web", taken); err == nil {
		t.Error("a pushed service took the name")
	}
	if err := e.rt.appNameCheck(ctx, "web-br-other"); err != nil {
		t.Errorf("a free name was refused: %v", err)
	}
}

// A webhook must not reach a local preview by naming its reserved branch or its slug.
func TestLocalPreview_BranchEventsLeaveItAlone(t *testing.T) {
	e := newLocalPreviewEnv(t)
	e.send(t, "try")
	ctx := context.Background()
	gs := store.GitSource{ServiceName: "web", Branch: "main"}
	for _, branch := range []string{localPreviewPrefix + "try", branchSlug("web", localPreviewPrefix+"try")} {
		if status, _ := e.rt.teardownBranchDeployForDelete(ctx, "web", gs, branch); status != http.StatusOK {
			t.Fatalf("delete of %q = %d", branch, status)
		}
	}
	if rows, _ := e.db.ListBranchDeploysByApp(ctx, "web"); len(rows) != 1 {
		t.Fatalf("rows = %+v, want the preview kept", rows)
	}
}
