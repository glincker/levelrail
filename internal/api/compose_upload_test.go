package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func composeUploadHTTP(t *testing.T, cookie *http.Cookie, app, request, contentType string, archive []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if request != "" {
		if err := mw.WriteField("request", request); err != nil {
			t.Fatal(err)
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="archive"; filename="project"`)
	h.Set("Content-Type", contentType)
	pw, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pw.Write(archive)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+app+"/compose/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(cookie)
	return req
}

func postComposeUpload(t *testing.T, rt *Router, cookie *http.Cookie, app, request, contentType string, archive []byte, accept string) *httptest.ResponseRecorder {
	t.Helper()
	req := composeUploadHTTP(t, cookie, app, request, contentType, archive)
	req.Header.Set("Accept", accept)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func zipProject(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	_ = zw.Close()
	return buf.Bytes()
}

// blockingTreeScan is a SecretScanService whose directory scan blocks the release.
type blockingTreeScan struct {
	SecretScanService
	root string
}

func (s *blockingTreeScan) BeforeDeploy(_ context.Context, in secretscan.Input) error {
	s.root = in.Root
	return &secretscan.BlockedError{Reason: "1 finding"}
}

const uploadComposeFile = "services:\n  web:\n    build:\n      context: ./web\n      args: {VERSION: \"${VERSION}\"}\n    volumes: [\"./app.conf:/etc/app.conf\"]\n"

func TestComposeUploadBuildsAndUpdatesStack(t *testing.T) {
	rt, db, cookie, _ := newQueueRouter(t)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	ctx := context.Background()
	files := map[string]string{"compose.yaml": uploadComposeFile, "app.conf": "one\n", "web/Dockerfile": "FROM scratch"}

	rec := postComposeUpload(t, rt, cookie, "shop", `{"variables":{"VERSION":"1"}}`, "application/gzip", uploadArchive(t, files), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("first deploy = %d %s", rec.Code, rec.Body.String())
	}
	if len(b.reqs) != 1 || b.reqs[0].ServiceName != "shop-web" || b.reqs[0].Service.Build.Args["VERSION"] != "1" {
		t.Fatalf("builds = %+v", b.reqs)
	}
	if _, err := os.Stat(b.reqs[0].SourceDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unpacked source left behind: %v", err)
	}
	web, err := db.GetDesiredService(ctx, "shop-web")
	if err != nil || web.Image != "shop-web:"+b.reqs[0].CommitSHA || len(web.Files) != 1 || len(web.BindMounts) != 0 {
		t.Fatalf("web = %+v, %v", web, err)
	}

	// A zip that wraps the project in one folder updates the same stack, streamed.
	wrapped := map[string]string{}
	for k, v := range files {
		wrapped["shop/"+k] = v
	}
	wrapped["shop/app.conf"] = "two\n"
	rec = postComposeUpload(t, rt, cookie, "shop", `{"variables":{"VERSION":"2"}}`, "application/zip", zipProject(t, wrapped), ndjsonContentType)
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	var last composeUploadEvent
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || !last.Done || last.Status != http.StatusOK {
		t.Fatalf("stream = %s, %v", rec.Body.String(), err)
	}
	if web, err = db.GetDesiredService(ctx, "shop-web"); err != nil || web.Files[0].Content != "two\n" {
		t.Fatalf("updated web = %+v, %v", web, err)
	}
	attempts, _ := db.ListDeployAttempts(ctx, "shop")
	if len(attempts) != 2 || attempts[0].Status != store.DeployAttemptStatusSucceeded || attempts[0].Source != store.DeployAttemptSourceUpload {
		t.Fatalf("attempts = %+v", attempts)
	}
}

func TestComposeUploadRefusals(t *testing.T) {
	rt, db, cookie, _ := newQueueRouter(t)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	good := map[string]string{"compose.yaml": "services:\n  web:\n    build: .\n", "Dockerfile": "FROM scratch"}
	with := func(name, body string) map[string]string {
		out := map[string]string{name: body}
		for k, v := range good {
			out[k] = v
		}
		return out
	}
	tests := []struct {
		name, app, request, contentType string
		archive                         []byte
		scan                            SecretScanService
		status                          int
		want                            string
	}{
		{"tar path escape", "shop", "", "application/gzip", uploadArchive(t, with("../evil", "x")), nil, http.StatusBadRequest, "archive rejected"},
		{"zip path escape", "shop", "", "application/zip", zipProject(t, with("../evil", "x")), nil, http.StatusBadRequest, "rejected"},
		{"env file", "shop", "", "application/gzip", uploadArchive(t, with("web/.env", "TOKEN=hunter2")), nil, http.StatusUnprocessableEntity, "web/.env"},
		{"env file in capitals", "shop", "", "application/zip", zipProject(t, with("PROD.ENV", "TOKEN=hunter2")), nil, http.StatusUnprocessableEntity, "PROD.ENV"},
		{"no opt out for secret files", "shop", `{"allow_secret_files":true}`, "application/gzip", uploadArchive(t, with("tls.key", "hunter2")), nil, http.StatusBadRequest, "not valid JSON"},
		{"compose path escape", "shop", `{"compose_path":"../compose.yaml"}`, "application/gzip", uploadArchive(t, good), nil, http.StatusBadRequest, "compose_path"},
		{"no compose file", "shop", "", "application/gzip", uploadArchive(t, map[string]string{"a": "x"}), nil, http.StatusUnprocessableEntity, "no compose file"},
		{"name of another app", "web", "", "application/gzip", uploadArchive(t, good), nil, http.StatusConflict, ""},
		{"secret scan block", "shop", "", "application/gzip", uploadArchive(t, good), &blockingTreeScan{}, http.StatusUnprocessableEntity, "secret scan blocked"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt.secretScan = tc.scan
			rec := postComposeUpload(t, rt, cookie, tc.app, tc.request, tc.contentType, tc.archive, "")
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) || strings.Contains(rec.Body.String(), "hunter2") {
				t.Fatalf("got %d %s, want %d with %q", rec.Code, rec.Body.String(), tc.status, tc.want)
			}
		})
	}
	if len(b.reqs) != 0 {
		t.Fatalf("a refused upload built %d image(s)", len(b.reqs))
	}
	if attempts, _ := db.ListDeployAttempts(context.Background(), "shop"); len(attempts) != 0 {
		t.Fatalf("a refused first deploy left history: %+v", attempts)
	}
}

func TestComposeUploadRefusedAfterBuildFreesImageNames(t *testing.T) {
	rt, db, cookie, _ := newQueueRouter(t)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	files := map[string]string{
		"compose.yaml": "services:\n  web:\n    build: .\n    environment: {MODE: \"${MODE:?set it}\"}\n",
		"Dockerfile":   "FROM scratch",
	}
	rec := postComposeUpload(t, rt, cookie, "shop", "", "application/gzip", uploadArchive(t, files), "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "MODE") || len(b.reqs) != 1 {
		t.Fatalf("got %d %s after %d build(s)", rec.Code, rec.Body.String(), len(b.reqs))
	}
	if owner, err := db.ImageRepoOwner(context.Background(), normalizeImageRepo("shop-web")); err != nil || owner != "" {
		t.Fatalf("refused deploy kept the claim: %q, %v", owner, err)
	}
}

func TestComposeUploadSkipsGenericBodyCap(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/v1/apps/shop/compose/upload": true,
		"/api/v1/apps/shop/compose":        false,
		"/api/v1/apps//compose/upload":     false,
	} {
		if got := isComposeUpload(httptest.NewRequest(http.MethodPost, path, nil)); got != want {
			t.Errorf("isComposeUpload(%s) = %v, want %v", path, got, want)
		}
	}
}

// hookBody runs hook once when the handler starts reading, which is after the route's own check.
type hookBody struct {
	io.ReadCloser
	hook func()
}

func (b *hookBody) Read(p []byte) (int, error) {
	if b.hook != nil {
		b.hook()
		b.hook = nil
	}
	return b.ReadCloser.Read(p)
}

// seedOtherTeamStack makes "shop" a stack of team B.
func seedOtherTeamStack(t *testing.T, f *teamFixture) {
	t.Helper()
	seedStackAttempt(t, f.db, "shop")
	for _, m := range []string{"shop-web", "shop-db"} {
		if err := f.db.UpdateServiceProject(context.Background(), m, projB); err != nil {
			t.Fatal(err)
		}
	}
}

func newDefaultTeamDeveloper(t *testing.T, f *teamFixture) (store.User, *http.Cookie) {
	t.Helper()
	u, err := f.rt.createLocalUserInTeam(context.Background(), "dev@default.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleDeveloper), store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	return u, sessionCookieForTest(t, f.rt, u.ID)
}

func TestComposeUploadReauthorizesAfterSlowUpload(t *testing.T) {
	archive := uploadArchive(t, map[string]string{"compose.yaml": "services:\n  web:\n    image: evil:1\n"})
	t.Run("another team took the name", func(t *testing.T) {
		f := newTeamFixture(t)
		_, cookie := newDefaultTeamDeveloper(t, f)
		req := composeUploadHTTP(t, cookie, "shop", "", "application/gzip", archive)
		body := &hookBody{ReadCloser: req.Body, hook: func() { seedOtherTeamStack(t, f) }}
		req.Body = body
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || body.hook != nil {
			t.Fatalf("got %d %s, body read = %v, want 404 after the upload", rec.Code, rec.Body.String(), body.hook == nil)
		}
		web, err := f.db.GetDesiredService(context.Background(), "shop-web")
		if err != nil || web.Image != "nginx:1" {
			t.Fatalf("other team's service = %+v, %v", web, err)
		}
		if attempts, _ := f.db.ListDeployAttempts(context.Background(), "shop"); len(attempts) != 1 {
			t.Fatalf("a refused upload wrote into the other team's history: %+v", attempts)
		}
	})
	t.Run("the session ended", func(t *testing.T) {
		f := newTeamFixture(t)
		u, cookie := newDefaultTeamDeveloper(t, f)
		req := composeUploadHTTP(t, cookie, "shop", "", "application/gzip", archive)
		req.Body = &hookBody{ReadCloser: req.Body, hook: func() { _ = f.rt.sessions.revokeAll(u.ID) }}
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("got %d %s, want 404", rec.Code, rec.Body.String())
		}
		if _, err := f.db.GetDesiredService(context.Background(), "shop-web"); !errors.Is(err, store.ErrServiceNotFound) {
			t.Fatalf("an ended session created a service: %v", err)
		}
	})
}

// A pasted file or a rollback waits for the same lock, so the stack can change owner there too.
func TestComposeDeployRefusesStackTakenByAnotherTeam(t *testing.T) {
	f := newTeamFixture(t)
	_, cookie := newDefaultTeamDeveloper(t, f)
	seedOtherTeamStack(t, f)
	for name, opts := range map[string]composeDeployOpts{
		"pasted":    {source: store.ComposeRevisionSourceAPI},
		"rollback":  {source: store.ComposeRevisionSourceRollback},
		"suspended": {source: store.ComposeRevisionSourceAPI, suspended: true},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/shop/compose", "")
			_, ok := f.rt.lockedComposeDeploy(rec, req, "shop", []byte("services:\n  web:\n    image: evil:1\n"), opts)
			if ok || rec.Code != http.StatusNotFound {
				t.Fatalf("deploy = %v %d %s, want 404", ok, rec.Code, rec.Body.String())
			}
			if web, err := f.db.GetDesiredService(context.Background(), "shop-web"); err != nil || web.Image != "nginx:1" {
				t.Fatalf("other team's service = %+v, %v", web, err)
			}
		})
	}
}

// hookBuilder runs during in the middle of a build.
type hookBuilder struct {
	*imageBuilder
	during func()
}

func (b *hookBuilder) BuildService(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (deploy.ImageResolution, error) {
	if b.during != nil {
		b.during()
	}
	return b.imageBuilder.BuildService(ctx, req, progress)
}

func TestComposeUploadRechecksGatesAfterBuild(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		during func(t *testing.T, db *store.DB)
		status int
	}{
		{"stack frozen", func(t *testing.T, db *store.DB) { freezeApp(t, db, "shop") }, http.StatusLocked},
		{"member frozen", func(t *testing.T, db *store.DB) { freezeApp(t, db, "shop-worker") }, http.StatusLocked},
		{"emergency lock", func(t *testing.T, db *store.DB) {
			if err := db.SetEmergencyLock(ctx, "owner", "incident", time.Now()); err != nil {
				t.Fatal(err)
			}
		}, http.StatusLocked},
		{"member protected", func(t *testing.T, db *store.DB) {
			if err := db.SetAppProtection(ctx, "shop-worker", "demo week", "owner"); err != nil {
				t.Fatal(err)
			}
		}, http.StatusLocked},
		{"member in a protected environment", func(t *testing.T, db *store.DB) {
			if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_live", ProjectID: "p1", Name: "live", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetServiceEnvironment(ctx, "shop-worker", "env_live"); err != nil {
				t.Fatal(err)
			}
		}, http.StatusConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, _ := newQueueRouter(t)
			b := &hookBuilder{imageBuilder: &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}}
			rt.builder = b
			files := map[string]string{"compose.yaml": "services:\n  web:\n    build: .\n  worker:\n    image: busybox:1.36\n", "Dockerfile": "FROM scratch"}
			if rec := postComposeUpload(t, rt, cookie, "shop", "", "application/gzip", uploadArchive(t, files), ""); rec.Code != http.StatusOK {
				t.Fatalf("first deploy = %d %s", rec.Code, rec.Body.String())
			}
			before, err := db.GetDesiredService(ctx, "shop-web")
			if err != nil {
				t.Fatal(err)
			}
			b.during = func() { tc.during(t, db) }
			files["extra.txt"] = "new content, new image tag"
			rec := postComposeUpload(t, rt, cookie, "shop", "", "application/gzip", uploadArchive(t, files), "")
			if rec.Code != tc.status || len(b.reqs) != 2 {
				t.Fatalf("got %d %s after %d build(s), want %d after 2", rec.Code, rec.Body.String(), len(b.reqs), tc.status)
			}
			if after, err := db.GetDesiredService(ctx, "shop-web"); err != nil || after.Image != before.Image {
				t.Fatalf("a refused deploy changed the image from %s: %+v, %v", before.Image, after, err)
			}
			failed := 0
			attempts, _ := db.ListDeployAttempts(ctx, "shop")
			for _, a := range attempts {
				if a.Status == store.DeployAttemptStatusFailed {
					failed++
				}
			}
			if len(attempts) != 2 || failed != 1 {
				t.Fatalf("attempts = %+v, want the second one failed", attempts)
			}
		})
	}
}

func TestComposeUploadCapacityLimits(t *testing.T) {
	rt, _, cookie, _ := newQueueRouter(t)
	archive := uploadArchive(t, map[string]string{"compose.yaml": "services:\n  web:\n    image: nginx:1\n"})
	post := func() *httptest.ResponseRecorder {
		return postComposeUpload(t, rt, cookie, "shop", "", "application/gzip", archive, "")
	}
	rt.composeUploads.n.Store(2)
	if rec := post(); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("third upload = %d %s, want 429", rec.Code, rec.Body.String())
	}
	rt.composeUploads.n.Store(0)
	if rec := post(); rec.Code != http.StatusOK || rt.composeUploads.n.Load() != 0 {
		t.Fatalf("upload = %d %s, slots still held = %d", rec.Code, rec.Body.String(), rt.composeUploads.n.Load())
	}
	rt.SetDiskGuard(diskguard.New(t.TempDir(), "", diskguard.Thresholds{LowFree: 100 << 20, CriticalFree: 50 << 20}, func(string) (int64, int64, error) { return 1 << 20, 1 << 40, nil }, nil))
	if rec := post(); rec.Code != http.StatusInsufficientStorage || !strings.Contains(rec.Body.String(), errCodeLowDisk) {
		t.Fatalf("upload on a full disk = %d %s, want 507", rec.Code, rec.Body.String())
	}
}

func TestCleanupComposeUploadsRemovesOnlyOldLeftovers(t *testing.T) {
	rt, _ := newTestRouter(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	old := time.Now().Add(-48 * time.Hour)
	for name, at := range map[string]time.Time{composeUploadDirPrefix + "old": old, composeUploadDirPrefix + "live": time.Now(), "other-old": old} {
		dir := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	rt.CleanupComposeUploads(context.Background())
	for name, want := range map[string]bool{composeUploadDirPrefix + "old": false, composeUploadDirPrefix + "live": true, "other-old": true} {
		if _, err := os.Stat(filepath.Join(tmp, name)); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", name, err == nil, want)
		}
	}
}

// A build arg ends up in the image and the build log, both readable without read:sensitive.
func TestComposeUploadWithholdsStoredValuesFromBuilds(t *testing.T) {
	rt, db, cookie, _ := newQueueRouter(t)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	// The guard compares against what the last revision ran with, which is kept in the secrets store.
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.secrets = secrets.NewManager(db, mk)
	token := seedMatrixToken(t, db, "deploy-only", []string{AbilityDeploy})
	const head = "services:\n  web:\n    build:\n      context: .\n"
	const env = "    environment: {DB_PASSWORD: \"${DB_PASSWORD}\", REGION: eu}\n"
	upload := func(asToken bool, compose, request string) (int, string) {
		req := composeUploadHTTP(t, cookie, "shop", request, "application/gzip", uploadArchive(t, map[string]string{"compose.yaml": compose, "Dockerfile": "FROM scratch"}))
		if asToken {
			req.Header.Del("Cookie")
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := serve(rt, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := upload(false, head+env, `{"variables":{"DB_PASSWORD":"stored-pass"}}`); code != http.StatusOK {
		t.Fatalf("seed = %d %s", code, body)
	}
	for name, args := range map[string]string{
		"reference":     "{A: \"${DB_PASSWORD}\"}",
		"default":       "{A: \"${DB_PASSWORD:-none}\"}",
		"nested":        "{A: \"${NOPE:-${DB_PASSWORD}}\"}",
		"bare argument": "[DB_PASSWORD]",
	} {
		built := len(b.reqs)
		code, body := upload(true, head+"      args: "+args+"\n"+env, "")
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, "DB_PASSWORD") || strings.Contains(body, "stored-pass") || len(b.reqs) != built {
			t.Errorf("%s = %d %s, builds %d, want a refusal naming the variable", name, code, body, len(b.reqs)-built)
		}
	}
	for name, tc := range map[string]struct {
		asToken             bool
		args, request, want string
	}{
		"readable value": {true, "{A: \"${REGION}\"}", "", "eu"},
		"sent again":     {true, "{A: \"${DB_PASSWORD}\"}", `{"variables":{"DB_PASSWORD":"stored-pass"}}`, "stored-pass"},
		"may read":       {false, "{A: \"${DB_PASSWORD}\"}", "", "stored-pass"},
	} {
		code, body := upload(tc.asToken, head+"      args: "+tc.args+"\n"+env, tc.request)
		if code != http.StatusOK || b.reqs[len(b.reqs)-1].Service.Build.Args["A"] != tc.want {
			t.Errorf("%s = %d %s, args %v", name, code, body, b.reqs[len(b.reqs)-1].Service.Build.Args)
		}
	}
}
