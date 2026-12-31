package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/store"
)

// imageBuilder answers BuildService with a new image ID per call.
type imageBuilder struct {
	*fakeBuilder
	reqs []deploy.Request
	fail error
}

func (b *imageBuilder) BuildService(_ context.Context, req deploy.Request, _ func(build.ProgressEvent)) (deploy.ImageResolution, error) {
	if b.fail != nil {
		return deploy.ImageResolution{}, b.fail
	}
	b.reqs = append(b.reqs, req)
	id := "sha256:" + strings.Repeat(strconv.Itoa(len(b.reqs)), 64)
	return deploy.ImageResolution{Image: req.ImageRepo + ":" + req.CommitSHA, Digest: id, LocalID: id, Reason: store.DigestReasonLocalBuild}, nil
}

func writeRepo(t *testing.T, repo, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, "docker", name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestComposeGitSourceBuildsAndRollsBack(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	gs := connectStack(t, rt, db, cookie)
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    build: .\n    volumes: [\"./app.conf:/etc/app.conf\"]\n  worker:\n    image: busybox:1.36\n")
	writeRepo(t, repo, "app.conf", "one\n")

	if _, msg, a := pushCompose(t, rt, db, gs, string(pushPayload("bbb"))); a.Status != store.DeployAttemptStatusSucceeded {
		t.Fatalf("push = %q, attempt %+v", msg, a)
	}
	if len(b.reqs) != 1 || b.reqs[0].ServiceName != "stack-web" || b.reqs[0].Service.Build.BaseDirectory != "docker" || b.reqs[0].AttemptID == "" {
		t.Fatalf("builds = %+v", b.reqs)
	}
	first, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil || first.Image != "stack-web:bbb" || first.LocalImageID() == "" || len(first.Files) != 1 || len(first.BindMounts) != 0 {
		t.Fatalf("web = %+v, %v", first, err)
	}

	writeRepo(t, repo, "app.conf", "two\n")
	if _, msg, a := pushCompose(t, rt, db, gs, `{"ref":"refs/heads/main","before":"bbb","after":"ccc"}`); a.Status != store.DeployAttemptStatusSucceeded {
		t.Fatalf("second push = %q, attempt %+v", msg, a)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/stack/compose/rollback", `{}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
	}
	back, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil || back.Image != first.Image || back.LocalImageID() != first.LocalImageID() || back.Files[0].Content != "one\n" || len(b.reqs) != 2 {
		t.Fatalf("rolled back web = %+v, builds %d, %v", back, len(b.reqs), err)
	}
}

func TestComposeGitSourceBuildRefusalKeepsRunningStack(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil), fail: errors.New("deploy: service \"stack-web\": build: exit code 1")}
	rt.builder = b
	gs := connectStack(t, rt, db, cookie)
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    build: .\n")
	_, _, a := pushCompose(t, rt, db, gs, string(pushPayload("bbb")))
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "exit code 1") {
		t.Fatalf("attempt = %+v", a)
	}
	if web, err := db.GetDesiredService(ctx, "stack-web"); err != nil || web.Image != "nginx:1.27" {
		t.Fatalf("web = %+v, %v", web, err)
	}

	// Another app's name is refused before its image could be retagged.
	b.fail = nil
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "stack-api", Image: "stack-api:old", Port: 80}); err != nil {
		t.Fatal(err)
	}
	writeRepo(t, repo, "compose.yml", "services:\n  api:\n    build: .\n")
	_, _, a = pushCompose(t, rt, db, gs, `{"ref":"refs/heads/main","before":"bbb","after":"ccc"}`)
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "already exists") || len(b.reqs) != 0 {
		t.Fatalf("attempt = %+v, builds %d", a, len(b.reqs))
	}
}

func TestComposeGitSourceBuildClaimsImageRepos(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	gs := connectStack(t, rt, db, cookie)
	writeRepo(t, repo, "compose.yml", "services:\n  api:\n    build: .\n  jobs:\n    build: .\n")

	// Another app builds to the repo this stack would tag, so nothing is built.
	squatRepo(t, db, "stack-jobs")
	_, _, a := pushCompose(t, rt, db, gs, string(pushPayload("bbb")))
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "already used by another app") || len(b.reqs) != 0 {
		t.Fatalf("attempt = %+v, builds %d", a, len(b.reqs))
	}
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("stack-api")); owner != "" {
		t.Fatalf("refused deploy kept the claim of %q", owner)
	}

	if err := db.ReleaseImageRepos(ctx, "holder"); err != nil {
		t.Fatal(err)
	}
	b.fail = errors.New("exit code 1")
	if _, _, a = pushCompose(t, rt, db, gs, `{"ref":"refs/heads/main","before":"bbb","after":"ccc"}`); a.Status != store.DeployAttemptStatusFailed {
		t.Fatalf("attempt = %+v", a)
	}
	for _, n := range []string{"stack-api", "stack-jobs"} {
		if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo(n)); owner != "" {
			t.Fatalf("failed build kept the claim on %s", n)
		}
	}

	b.fail = nil
	if _, _, a = pushCompose(t, rt, db, gs, `{"ref":"refs/heads/main","before":"ccc","after":"ddd"}`); a.Status != store.DeployAttemptStatusSucceeded || len(b.reqs) != 2 {
		t.Fatalf("attempt = %+v, builds %d", a, len(b.reqs))
	}
	if owner, _ := db.ImageRepoOwner(ctx, normalizeImageRepo("stack-api")); owner != "stack-api" {
		t.Fatalf("owner = %q", owner)
	}
}

func TestComposeGitSourceBuildLimit(t *testing.T) {
	t.Setenv("APP_COMPOSE_REPO_MAX_BUILDS", "1")
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	gs := connectStack(t, rt, db, cookie)
	writeRepo(t, repo, "compose.yml", "services:\n  api:\n    build: .\n  jobs:\n    build: .\n")
	_, _, a := pushCompose(t, rt, db, gs, string(pushPayload("bbb")))
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "compose.repo_max_builds") || len(b.reqs) != 0 {
		t.Fatalf("attempt = %+v, builds %d", a, len(b.reqs))
	}
}

func TestComposeGitSourceScansInlinedContent(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	scan := secretscan.New(secretscan.NewSQLStore(db), secretscan.DefaultLimits(), nil)
	rt.SetSecretScan(scan)
	gs := connectStack(t, rt, db, cookie)
	secret := "sk" + "_live_" + strings.Repeat("a1B2", 6)
	writeRepo(t, repo, "app.conf", "key = "+secret+"\n")
	writeRepo(t, repo, "app.env", "STRIPE="+secret+"\n")
	push := func(after, svc string) store.DeployAttempt {
		writeRepo(t, repo, "compose.yml", "services:\n  web:\n    image: nginx:1.27\n"+svc)
		_, _, a := pushCompose(t, rt, db, gs, `{"ref":"refs/heads/main","before":"aaa","after":"`+after+`"}`)
		return a
	}

	// Warn, the default policy, records the finding and deploys.
	a := push("bbb", "    volumes: [\"./app.conf:/etc/app.conf\"]\n")
	run, err := scan.Run(ctx, a.ID)
	if a.Status != store.DeployAttemptStatusSucceeded || err != nil || len(run.Findings) != 1 || run.Findings[0].Path != "docker/app.conf" {
		t.Fatalf("attempt = %+v, run %+v, %v", a, run, err)
	}

	if _, err := scan.SetPolicy(ctx, "stack-web", "block"); err != nil {
		t.Fatal(err)
	}
	for after, svc := range map[string]string{
		"ccc": "    volumes: [\"./app.conf:/etc/app.conf\"]\n",
		"ddd": "    env_file: app.env\n",
		"eee": "    configs: [{source: c, target: /etc/c}]\nconfigs:\n  c: {file: app.conf}\n",
	} {
		a := push(after, svc)
		if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "secret scan blocked") || strings.Contains(a.Error, secret) {
			t.Fatalf("%s: attempt = %+v", after, a)
		}
	}
}
