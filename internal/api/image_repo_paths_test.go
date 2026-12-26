package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func squatRepo(t *testing.T, db *store.DB, repo string) {
	t.Helper()
	if _, err := db.ClaimImageRepo(context.Background(), normalizeImageRepo(repo), "holder"); err != nil {
		t.Fatalf("claim: %v", err)
	}
}

func TestImageRepoCreateRejectsOwnedRepo(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	squatRepo(t, db, "taken")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"taken","image":"nginx:1","port":80}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("create status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(context.Background(), "taken"); err == nil {
		t.Fatal("app was saved despite the conflict")
	}
}

func TestImageRepoCloneRejectsOwnedRepo(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "src", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	squatRepo(t, db, "src-copy")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/src/clone", `{"new_name":"src-copy"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("clone status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
}

func TestImageRepoComposeRejectsOwnedRepo(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	for _, n := range []string{"squat", "squat-s", "squat_s", "s"} {
		squatRepo(t, db, n)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/squat/compose", "services:\n  s:\n    image: alpine:3.20\n"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("compose status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
}

func TestImageRepoImportAndSetImageRejectOwnedRepo(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	squatRepo(t, db, "imp")
	svc := store.DesiredService{Name: "imp", Image: "nginx:1", Port: 80}
	if st, _ := rt.checkServiceImageRepo(ctx, svc); st != http.StatusConflict {
		t.Fatalf("import gate status = %d, want 409", st)
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.setDesiredImage(ctx, svc, "imp:0123456789abcdef0123456789abcdef01234567"); err == nil {
		t.Fatal("setDesiredImage accepted an owned repo")
	}
}

const builtTag = "0123456789abcdef0123456789abcdef01234567"

func seedBuiltApp(t *testing.T, db *store.DB, name string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: name + ":" + builtTag, Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ClaimImageRepo(ctx, normalizeImageRepo(name), name); err != nil {
		t.Fatal(err)
	}
}

func TestImageRepoCloneOfBuiltAppKeepsSourceClaim(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedBuiltApp(t, db, "built")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/built/clone", `{"new_name":"built-copy"}`))
	if rec.Code >= 300 {
		t.Fatalf("clone status = %d; body = %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("built")); owner != "built" {
		t.Fatalf("source repo owner = %q, want built", owner)
	}
	if got := rt.ownImageRepo(ctx, "built-copy", "built:"+builtTag); got != "built-copy" {
		t.Fatalf("clone repo = %q, want built-copy", got)
	}
	// The source can still gate its own build after the clone exists.
	if st, msg := rt.checkFinalImageRepo(ctx, "built", "built", true); st != 0 {
		t.Fatalf("source gate = %d %s", st, msg)
	}
	// First build of the clone claims its own repo.
	if st, msg := rt.checkFinalImageRepo(ctx, "built-copy", rt.ownImageRepo(ctx, "built-copy", "built:"+builtTag), true); st != 0 {
		t.Fatalf("clone build gate = %d %s", st, msg)
	}
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("built-copy")); owner != "built-copy" {
		t.Fatalf("clone repo owner = %q, want built-copy", owner)
	}
}

func TestImageRepoFailedSaveReleasesClaim(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if st, msg := rt.checkServiceImageRepo(ctx, store.DesiredService{Name: "gone", Image: "nginx:1"}); st != 0 {
		t.Fatalf("gate = %d %s", st, msg)
	}
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("gone")); owner != "gone" {
		t.Fatalf("claim owner = %q", owner)
	}
	rt.releaseImageRepoClaim(ctx, "gone")
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("gone")); owner != "" {
		t.Fatalf("claim not released, owner = %q", owner)
	}
}

// Another app's locally built image is refused on every path that asks to run it.
func TestImageRepoRefusesImageBuiltForAnotherApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	seedBuiltApp(t, db, "built")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	foreign := "built:" + builtTag
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/apps", `{"name":"fresh","image":"` + foreign + `","port":80}`},
		{http.MethodPut, "/api/v1/apps/web", `{"image":"` + foreign + `","port":80}`},
		{http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"` + foreign + `"}`},
		{http.MethodPost, "/api/v1/apps/web/canary", `{"image":"` + foreign + `","weight":10}`},
		{http.MethodPost, "/api/v1/apps/stack/compose", "services:\n  s:\n    image: " + foreign + "\n"},
		{http.MethodPut, "/api/v1/apps/web/helpers", `{"sidecars":[{"name":"h","image":"` + foreign + `"}]}`},
	} {
		rec := serve(rt, authedRequest(t, cookie, c.method, c.path, c.body))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "built on this server for app built") || !strings.Contains(rec.Body.String(), "Promote or clone") {
			t.Fatalf("%s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if _, err := (&importApplier{rt: rt}).CreateApp(ctx, platformimport.AppPlan{Name: "imported", Image: foreign, Port: 80, Replicas: 1}); err == nil || !strings.Contains(err.Error(), "built on this server for app built") {
		t.Fatalf("import = %v", err)
	}
	helper := store.DesiredService{Name: "web", Image: "nginx:1", Sidecars: []spec.Sidecar{{Name: "h", Image: foreign}}}
	if _, err := rt.AdmitHelperImages(ctx, helper, ""); err == nil || !strings.Contains(err.Error(), "built on this server for app built") {
		t.Fatalf("spec deploy helper = %v", err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "nginx:1" || len(svc.Sidecars) != 0 {
		t.Fatalf("a refused write was saved: %+v, %v", svc, err)
	}
}

// Ownership is about local builds: apps may share a registry image, also one an app claimed or named itself after.
func TestCheckRunImage(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	for _, repo := range []string{"built", "nginx", "ghcr.io/acme/web", "registry.example.com/acme/api"} {
		squatRepo(t, db, repo)
	}
	local := "registry.example.com/acme/api:" + builtTag
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dpl_1", ServiceName: "holder", Image: local, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptDigest(ctx, "dpl_1", "sha256:"+strings.Repeat("a", 64), store.DigestReasonLocalBuild); err != nil {
		t.Fatal(err)
	}
	// A build from before its repo was claimed, and an app handed another app's image by a clone or promotion.
	unclaimed := "fan-api:v1"
	for _, svc := range []store.DesiredService{{Name: "fan-api", Image: unclaimed}, {Name: "keeps", Image: "built:" + builtTag}} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dpl_2", ServiceName: "fan-api", Image: unclaimed, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptDigest(ctx, "dpl_2", "sha256:"+strings.Repeat("d", 64), store.DigestReasonLocalBuild); err != nil {
		t.Fatal(err)
	}
	if st, msg := rt.checkRunImage(ctx, "stack-web", "built:"+builtTag, "stack-web", "holder"); st != 0 {
		t.Errorf("a service of the same stack = %d %s", st, msg)
	}
	for _, tc := range []struct {
		app, image string
		want       int
	}{
		{"web", "built:" + builtTag, http.StatusConflict},
		{"web", "docker.io/library/built:" + builtTag, http.StatusConflict},
		{"holder", "built:" + builtTag, 0},
		{"web", local, http.StatusConflict},
		{"web", "ghcr.io/acme/web:" + builtTag, 0},
		{"web", "nginx:1", 0},
		{"web", "Not An Image", http.StatusBadRequest},
		{"web", "sha256:" + strings.Repeat("a", 64), http.StatusBadRequest},
		{"holder", strings.Repeat("a", 12), http.StatusBadRequest},
		{"web", "docker.io/library/deadbeef", http.StatusBadRequest},
		{"web", "deadbeef:1", 0},
		{"web", unclaimed, http.StatusConflict},
		{"fan-api", unclaimed, 0},
		{"keeps", "built:" + builtTag, 0},
	} {
		if st, msg := rt.checkRunImage(ctx, tc.app, tc.image); st != tc.want {
			t.Errorf("%s runs %s = %d %s, want %d", tc.app, tc.image, st, msg, tc.want)
		}
	}
}

func TestTrialRefusesImageBuiltForAnotherApp(t *testing.T) {
	rt, db := newCandidateRouter(t)
	seedBuiltApp(t, db, "built")
	rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"built:`+builtTag+`"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "built on this server for app built") {
		t.Fatalf("trial = %d %s", rec.Code, rec.Body)
	}
}

// A build that failed for an app that does not exist gives the repo back; another app's repo is never built into.
func TestAdmitBuildRepoClaims(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	owner := func() string {
		o, err := db.ImageRepoOwner(ctx, normalizeImageRepo("shop-api"))
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	release, err := rt.AdmitBuildRepo(ctx, "shop-api", "shop-api")
	if err != nil || owner() != "shop-api" {
		t.Fatalf("claim = %v, owner %q", err, owner())
	}
	if _, err := rt.AdmitBuildRepo(ctx, "other", "shop-api"); err == nil {
		t.Fatal("another app may build into a claimed repo")
	}
	release()
	if o := owner(); o != "" {
		t.Fatalf("owner after a failed first deploy = %q", o)
	}
	if release, err = rt.AdmitBuildRepo(ctx, "shop-api", "shop-api"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-api", Image: "shop-api:1"}); err != nil {
		t.Fatal(err)
	}
	release()
	if o := owner(); o != "shop-api" {
		t.Fatalf("a saved app lost its repo, owner %q", o)
	}
}
