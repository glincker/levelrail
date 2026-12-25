package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// sendFolderPreview uploads files for app and asks for a preview of them.
func sendFolderPreview(t *testing.T, rt *Router, cookie *http.Cookie, app, buildJSON string, files map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+app+"/uploads", bytes.NewReader(uploadArchive(t, files)))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code >= http.StatusBadRequest {
		return rec
	}
	var up sourceUploadResource
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil || up.Hash == "" {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/branch-deploys/local",
		`{"name":"try","upload_hash":"`+up.Hash+`","build":`+buildJSON+`}`))
	rt.previewDeploys.Wait()
	return rec
}

// folderPreviewRow is the one folder preview of app.
func folderPreviewRow(t *testing.T, db *store.DB, app string) store.BranchDeploy {
	t.Helper()
	rows, err := db.ListBranchDeploysByApp(context.Background(), app)
	if err != nil || len(rows) != 1 {
		t.Fatalf("branch deploys = %+v, %v, want one", rows, err)
	}
	return rows[0]
}

func deleteFolderPreview(t *testing.T, rt *Router, cookie *http.Cookie, row store.BranchDeploy) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/"+row.AppName+"/branch-deploys/"+row.Slug, ""))
	if rec.Code >= http.StatusMultiStatus {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
}

func TestFolderPreview_StaticSite(t *testing.T) {
	rt, db, _, builder, _, mainDir := setUpStaticPreviewApp(t)
	rt.dataDir = t.TempDir()
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if rec := sendFolderPreview(t, rt, cookie, "web", `{"type":"static"}`, map[string]string{"index.html": "hi"}); rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	row := folderPreviewRow(t, db, "web")
	if row.Status != store.BranchDeployActive || len(builder.calls) != 1 || builder.calls[0].Service.Build.Type != spec.BuildStatic || builder.calls[0].ServiceName != row.DeployAppID {
		t.Fatalf("row = %+v, builds = %+v", row, builder.calls)
	}
	site, err := db.GetStaticSite(ctx, row.DeployAppID)
	if err != nil || site.Owner != row.DeployAppID {
		t.Fatalf("site = %+v, %v, want it owned by the preview", site, err)
	}

	rt.staticOrphanGrace = time.Nanosecond
	time.Sleep(5 * time.Millisecond)
	if removed, err := rt.SweepOrphanStaticSites(ctx); err != nil || len(removed) != 0 {
		t.Fatalf("orphan sweep removed %v, %v", removed, err)
	}

	deleteFolderPreview(t, rt, cookie, row)
	if _, err := db.GetStaticSite(ctx, row.DeployAppID); err == nil {
		t.Fatal("the preview site is still published")
	}
	assertMainSiteIntact(t, db, mainDir)
}

// A branch deploy name proves nothing, so a site someone else published under it stays.
func TestFolderPreview_KeepsForeignStaticSite(t *testing.T) {
	rt, db, _, _, _, _ := setUpStaticPreviewApp(t)
	ctx := context.Background()
	for _, owner := range []string{"other", ""} {
		name := "web-br-x" + owner
		if err := db.SaveStaticSite(ctx, store.StaticSite{Name: name, RootDir: t.TempDir(), Owner: owner}); err != nil {
			t.Fatal(err)
		}
		if left := rt.teardownOwnedPreviewSite(ctx, name, name); len(left) != 0 {
			t.Fatalf("teardown reported %v", left)
		}
		if _, err := db.GetStaticSite(ctx, name); err != nil {
			t.Fatalf("site with owner %q was removed: %v", owner, err)
		}
	}
}

func TestFolderPreview_ComposeStack(t *testing.T) {
	rt, db, cookie, _, _ := newComposeGitRouter(t)
	rt.dataDir = t.TempDir()
	rt.builder = &sequencedBuilder{db: db}
	ctx := context.Background()
	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatal(err)
	}
	web.Env = map[string]string{"PROD_VALUE": "prod-value-not-real"}
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatal(err)
	}

	// No repository: the pasted compose file already makes it a compose app.
	if rec := sendFolderPreview(t, rt, cookie, "stack", `{"type":""}`, map[string]string{"compose.yaml": previewStackFile}); rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	row := folderPreviewRow(t, db, "stack")
	if row.Status != store.BranchDeployActive {
		t.Fatalf("row = %+v", row)
	}
	got, err := db.ListServicesByApp(ctx, row.DeployAppID)
	if err != nil || len(got) != 2 {
		t.Fatalf("preview services = %+v, %v", got, err)
	}
	for _, s := range got {
		if len(s.PublishedPorts) != 0 {
			t.Errorf("%s publishes a host port: %+v", s.Name, s.PublishedPorts)
		}
		for _, v := range s.Volumes {
			if !strings.HasPrefix(v.Name, "app-"+row.DeployAppID+"-") {
				t.Errorf("%s mounts a volume outside the preview: %q", s.Name, v.Name)
			}
		}
		for k, v := range s.Env {
			if strings.Contains(v, "prod-value") {
				t.Errorf("%s got production env %s", s.Name, k)
			}
		}
	}

	deleteFolderPreview(t, rt, cookie, row)
	if left, _ := db.ListServicesByApp(ctx, row.DeployAppID); len(left) != 0 {
		t.Fatalf("services left after delete: %+v", left)
	}
	if prod, _ := db.ListServicesByApp(ctx, "stack"); len(prod) != 1 {
		t.Fatalf("production services = %+v", prod)
	}
}

func TestFolderPreview_ComposeRefusesBadFolder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"secret file", map[string]string{"compose.yaml": previewStackFile, ".env": "A=placeholder"}, "usually carry secrets"},
		{"no compose file", map[string]string{"index.html": "hi"}, "no compose file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, _, _ := newComposeGitRouter(t)
			rt.dataDir = t.TempDir()
			rt.builder = &sequencedBuilder{db: db}
			if rec := sendFolderPreview(t, rt, cookie, "stack", `{"type":""}`, tc.files); rec.Code != http.StatusAccepted {
				t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
			}
			row := folderPreviewRow(t, db, "stack")
			if row.Status != store.BranchDeployFailed || !strings.Contains(row.StatusReason, tc.want) {
				t.Fatalf("row = %+v, want a failure with %q", row, tc.want)
			}
			if got, _ := db.ListServicesByApp(context.Background(), row.DeployAppID); len(got) != 0 {
				t.Fatalf("services were started: %+v", got)
			}
		})
	}
}

// specRecorder keeps what a multi-service deploy asked for and stores each service's image.
type specRecorder struct {
	*sequencedBuilder
	last deploy.MultiRequest
}

func (b *specRecorder) DeploySpec(ctx context.Context, req deploy.MultiRequest, progress func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	b.last = req
	out, err := b.sequencedBuilder.DeploySpec(ctx, req, progress)
	for i := range out {
		svc, gerr := b.db.GetDesiredService(ctx, out[i].ServiceName)
		if img := req.Services[out[i].ServiceKey].Build.Image; gerr == nil && img != "" {
			svc.Image, out[i].Image = img, img
			if serr := b.db.SaveDesiredService(ctx, *svc); serr != nil {
				return nil, serr
			}
		}
	}
	return out, err
}

// setUpMultiPreviewApp turns "web" into an app of two built services and one that runs an image.
func setUpMultiPreviewApp(t *testing.T) (*Router, *store.DB, *http.Cookie, *specRecorder) {
	t.Helper()
	rt, db, _, sb := setUpPreviewApp(t)
	ctx := context.Background()
	rt.dataDir = t.TempDir()
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"api", "cache", "site"} {
		seedApp(t, db, "web-"+key)
		if err := db.UpdateServiceApp(ctx, "web-"+key, "web"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", Services: map[string]spec.Service{
		"api":   {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 8080, Env: map[string]spec.EnvVar{"API_KEY": {Secret: true}, "MODE": {Value: "plain"}}},
		"site":  {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
		"cache": {Build: spec.Build{Type: spec.BuildImage, Image: "redis:7"}, Port: 6379},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePreviewEnabled(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	b := &specRecorder{sequencedBuilder: sb}
	rt.builder = b
	return rt, db, loginTestSession(t, rt, db), b
}

func assertNoProductionSecrets(t *testing.T, services map[string]spec.Service) {
	t.Helper()
	for key, svc := range services {
		if _, ok := svc.Env["API_KEY"]; ok {
			t.Errorf("%s declares a production secret", key)
		}
		if _, ok := svc.Labels[spec.NoSharedEnvLabel]; !ok {
			t.Errorf("%s may receive shared variables, labels = %v", key, svc.Labels)
		}
	}
	if services["api"].Env["MODE"].Value != "plain" {
		t.Errorf("api env = %+v, want plain values kept", services["api"].Env)
	}
}

func TestFolderPreview_MultiServiceDropsSecrets(t *testing.T) {
	rt, db, cookie, b := setUpMultiPreviewApp(t)
	if rec := sendFolderPreview(t, rt, cookie, "web", `{"type":""}`, map[string]string{"Dockerfile": "FROM scratch"}); rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	row := folderPreviewRow(t, db, "web")
	if row.Status != store.BranchDeployActive || b.last.AppName != row.DeployAppID || len(b.last.Services) != 3 {
		t.Fatalf("row = %+v, request = %+v", row, b.last)
	}
	assertNoProductionSecrets(t, b.last.Services)
	deleteFolderPreview(t, rt, cookie, row)
	if left, _ := db.ListServicesByApp(context.Background(), row.DeployAppID); len(left) != 0 {
		t.Fatalf("services left after delete: %+v", left)
	}
	if prod, _ := db.ListServicesByApp(context.Background(), "web"); len(prod) != 3 {
		t.Fatalf("production services = %+v", prod)
	}
}

// One service apps follow the same rule: neither a folder nor an unverified image gets the app's secrets.
func TestFolderAndImagePreview_OneServiceDropsSecrets(t *testing.T) {
	seed := func(t *testing.T, db *store.DB) {
		t.Helper()
		ctx := context.Background()
		web, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		web.Env = map[string]string{"MODE": "plain"}
		web.SecretEnv = []store.SecretEnvRef{{Name: "API_KEY", Required: true}}
		web.VaultEnv = map[string]store.VaultEnvRef{"VAULT_KEY": {Path: "secret/web", Key: "key"}}
		if err := db.SaveDesiredService(ctx, *web); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetServiceBranchEnvOverride(ctx, "web", "local:*", "BRANCH_KEY", "", true); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, calls []deploy.Request) {
		t.Helper()
		if len(calls) != 1 {
			t.Fatalf("builds = %+v, want one", calls)
		}
		svc := calls[0].Service
		for _, key := range []string{"API_KEY", "VAULT_KEY", "BRANCH_KEY"} {
			if _, ok := svc.Env[key]; ok {
				t.Errorf("the preview declares %s", key)
			}
		}
		if svc.Env["MODE"].Value != "plain" || svc.Labels[spec.NoSharedEnvLabel] == "" {
			t.Errorf("env = %+v, labels = %v, want plain values and no shared variables", svc.Env, svc.Labels)
		}
	}
	t.Run("folder", func(t *testing.T) {
		e := newLocalPreviewEnv(t)
		seed(t, e.db)
		if rec := e.send(t, "try"); rec.Code != http.StatusAccepted {
			t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
		}
		check(t, e.b.calls)
	})
	t.Run("image", func(t *testing.T) {
		rt, db, _, builder := setUpPreviewApp(t)
		seed(t, db)
		if rec := postImagePreview(t, rt, loginTestSession(t, rt, db), "7"); rec.Code != http.StatusCreated {
			t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
		}
		check(t, builder.calls)
	})
	t.Run("pull request from git keeps them", func(t *testing.T) {
		rt, db, secret, builder := setUpPreviewApp(t)
		seed(t, db)
		if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
			t.Fatalf("webhook = %d %s", rec.Code, rec.Body.String())
		}
		rt.previewDeploys.Wait()
		if len(builder.calls) != 1 {
			t.Fatalf("builds = %+v, want one", builder.calls)
		}
		svc := builder.calls[0].Service
		if !svc.Env["API_KEY"].Secret || svc.Env["VAULT_KEY"].Vault == nil || svc.Labels[spec.NoSharedEnvLabel] != "" {
			t.Errorf("env = %+v, labels = %v, want the app's secrets and shared variables", svc.Env, svc.Labels)
		}
	})
}

func TestFolderPreview_UploadsGoWithTheGroup(t *testing.T) {
	rt, _, cookie, _ := setUpMultiPreviewApp(t)
	ctx := context.Background()
	if rec := sendFolderPreview(t, rt, cookie, "web", `{"type":""}`, map[string]string{"Dockerfile": "FROM scratch"}); rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	stored := func() int {
		t.Helper()
		list, err := rt.uploadStore().List("web")
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	for i, name := range []string{"web-api", "web-cache", "web-site"} {
		if stored() != 1 {
			t.Fatalf("uploads = %d after %d deletes, want them kept while a service is left", stored(), i)
		}
		if _, err := rt.deleteApp(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	if n := stored(); n != 0 {
		t.Fatalf("%d uploads left after the app was deleted", n)
	}
}

func TestFolderPreview_ShapeRefusals(t *testing.T) {
	folder := map[string]string{"Dockerfile": "FROM scratch"}
	refused := func(t *testing.T, rec *httptest.ResponseRecorder, status int, want string) {
		t.Helper()
		if rec.Code != status || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("status = %d %s, want %d with %q", rec.Code, rec.Body.String(), status, want)
		}
	}
	t.Run("one service app", func(t *testing.T) {
		e := newLocalPreviewEnv(t)
		refused(t, sendFolderPreview(t, e.rt, e.cookie, "web", `{"type":"compose"}`, folder), http.StatusConflict, "runs one service")
		refused(t, sendFolderPreview(t, e.rt, e.cookie, "web", `{"type":"static"}`, folder), http.StatusConflict, "runs a container")
		refused(t, sendFolderPreview(t, e.rt, e.cookie, "web", `{"type":"image"}`, folder), http.StatusBadRequest, "build.type must be")
		refused(t, sendFolderPreview(t, e.rt, e.cookie, "ghost", `{"type":""}`, folder), http.StatusNotFound, "app not found")
	})
	t.Run("multi-service app", func(t *testing.T) {
		rt, db, cookie, b := setUpMultiPreviewApp(t)
		refused(t, sendFolderPreview(t, rt, cookie, "web", `{"type":"static"}`, folder), http.StatusConflict, "several services from its app.yaml")
		if err := db.DeleteGitSource(context.Background(), "web"); err != nil {
			t.Fatal(err)
		}
		refused(t, sendFolderPreview(t, rt, cookie, "web", `{"type":""}`, folder), http.StatusConflict, "connect its repository first")
		if b.last.AppName != "" {
			t.Fatalf("deployed %+v", b.last)
		}
	})
	t.Run("compose app", func(t *testing.T) {
		rt, _, cookie, _, _ := newComposeGitRouter(t)
		rt.dataDir = t.TempDir()
		refused(t, sendFolderPreview(t, rt, cookie, "stack", `{"type":"static"}`, folder), http.StatusConflict, "compose app")
	})
	t.Run("member requires signed commits", func(t *testing.T) {
		rt, db, cookie, b := setUpMultiPreviewApp(t)
		if err := db.SaveCommitSigning(context.Background(), store.CommitSigning{AppName: "web-api", Required: true}); err != nil {
			t.Fatal(err)
		}
		refused(t, sendFolderPreview(t, rt, cookie, "web", `{"type":""}`, folder), http.StatusConflict, "signed commits")
		if b.last.AppName != "" {
			t.Fatalf("deployed %+v", b.last)
		}
	})
	t.Run("signing policy cannot be read", func(t *testing.T) {
		rt, _, _, _ := setUpMultiPreviewApp(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if !rt.refuseUnsignedUpload(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), "web") {
			t.Fatal("an unreadable policy let the folder through")
		}
	})
	// One protected service holds previews of the whole stack.
	t.Run("protected member", func(t *testing.T) {
		rt, db, cookie, _ := setUpMultiPreviewApp(t)
		ctx := context.Background()
		if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, "web-site", "env_prod"); err != nil {
			t.Fatal(err)
		}
		refused(t, sendFolderPreview(t, rt, cookie, "web", `{"type":""}`, folder), http.StatusConflict, "folder previews are not allowed")
	})
}

func postImagesPreview(t *testing.T, rt *Router, cookie *http.Cookie, app, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/previews", body))
	return rec
}

func TestImagePreview_MultiService(t *testing.T) {
	rt, db, cookie, b := setUpMultiPreviewApp(t)
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"one image", `{"pr_number":7,"image":"ghcr.io/org/web:1"}`, "send images", http.StatusConflict},
		{"both", `{"pr_number":7,"image":"ghcr.io/org/web:1","images":{"api":"ghcr.io/org/api:1"}}`, "send one of them", http.StatusBadRequest},
		{"missing service", `{"pr_number":7,"images":{"api":"ghcr.io/org/api:1"}}`, "missing: site", http.StatusBadRequest},
		{"unknown service", `{"pr_number":7,"images":{"api":"ghcr.io/org/api:1","site":"ghcr.io/org/site:1","jobs":"ghcr.io/org/jobs:1"}}`, "no service named", http.StatusBadRequest},
		{"bad reference", `{"pr_number":7,"images":{"api":"NOT A REF"}}`, "images[", http.StatusBadRequest},
	} {
		if rec := postImagesPreview(t, rt, cookie, "web", tc.body); rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s = %d %s, want %d with %q", tc.name, rec.Code, rec.Body.String(), tc.status, tc.want)
		}
	}
	if b.last.AppName != "" {
		t.Fatalf("a refused request deployed %+v", b.last)
	}

	body := `{"pr_number":7,"images":{"api":"ghcr.io/org/api:1","site":"ghcr.io/org/site:1"}}`
	if rec := postImagesPreview(t, rt, cookie, "web", body); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	want := map[string]string{"api": "ghcr.io/org/api:1", "site": "ghcr.io/org/site:1", "cache": "redis:7"}
	checkImages := func(when string) {
		t.Helper()
		for key, img := range want {
			if got := b.last.Services[key].Build; got.Type != spec.BuildImage || got.Image != img {
				t.Errorf("%s: %s build = %+v, want image %s", when, key, got, img)
			}
		}
		assertNoProductionSecrets(t, b.last.Services)
	}
	checkImages("create")

	b.last = deploy.MultiRequest{}
	if rec := postPreviewAction(t, rt, cookie, 7, "redeploy", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("redeploy = %d %s", rec.Code, rec.Body.String())
	}
	rt.previewDeploys.Wait()
	checkImages("redeploy")

	if rec := postPreviewAction(t, rt, cookie, 7, "teardown", ""); rec.Code != http.StatusOK {
		t.Fatalf("teardown = %d %s", rec.Code, rec.Body.String())
	}
	if left, _ := db.ListServicesByApp(context.Background(), "web-pr-7"); len(left) != 0 {
		t.Fatalf("services left after teardown: %+v", left)
	}
}

func TestImagePreview_OneServiceRefusesImages(t *testing.T) {
	rt, db, _, builder := setUpPreviewApp(t)
	rec := postImagesPreview(t, rt, loginTestSession(t, rt, db), "web", `{"pr_number":7,"images":{"web":"ghcr.io/org/web:1"}}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "instead of images") || len(builder.calls) != 0 {
		t.Fatalf("status = %d %s, builds = %d", rec.Code, rec.Body.String(), len(builder.calls))
	}
}

func TestImagePreview_StaticRefused(t *testing.T) {
	rt, db, _, _, _, _ := setUpStaticPreviewApp(t)
	rec := postImagesPreview(t, rt, loginTestSession(t, rt, db), "web", `{"pr_number":7,"image":"ghcr.io/org/web:1"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "static site") {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
}

func TestImagePreview_Compose(t *testing.T) {
	const file = "services:\n  web:\n    build: .\n    ports: [\"80\"]\n  jobs:\n    build: ./jobs\n  db:\n    image: postgres:16\n"
	rt, db, cookie, calls, repo := newComposeGitRouter(t)
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	rt.builder = &sequencedBuilder{db: db}

	rec := postImagesPreview(t, rt, cookie, "stack", `{"pr_number":7,"sha":"abc123","images":{"web":"ghcr.io/org/web:1"}}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "missing: jobs") {
		t.Fatalf("missing image = %d %s, want a refusal that names jobs", rec.Code, rec.Body.String())
	}
	*calls = nil
	rec = postImagesPreview(t, rt, cookie, "stack", `{"pr_number":7,"sha":"abc123","images":{"web":"ghcr.io/org/web:1","jobs":"ghcr.io/org/jobs:1"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	// The sent sha is not verified, so it must not pick the compose file.
	if len(*calls) == 0 || slices.ContainsFunc(*calls, func(c fakeGitSourceFetchCall) bool { return c.sha != "main" }) {
		t.Fatalf("fetches = %+v, want only the production branch", *calls)
	}
	got, err := db.ListServicesByApp(context.Background(), "stack-pr-7")
	if err != nil || len(got) != 3 {
		t.Fatalf("preview services = %+v, %v", got, err)
	}
	for _, s := range got {
		if s.Name == "stack-pr-7-web" && s.Image != "ghcr.io/org/web:1" {
			t.Errorf("web image = %q", s.Image)
		}
	}
}
