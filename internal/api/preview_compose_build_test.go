package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func newPreviewBuildRouter(t *testing.T) (*Router, *store.DB, store.GitSource, *imageBuilder, *fakeImageInventory, string) {
	t.Helper()
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	b := &imageBuilder{fakeBuilder: newFakeBuilder("", nil)}
	rt.builder = b
	inv := &fakeImageInventory{}
	for _, tag := range []string{"stack-pr-7-web:sha1", "stack-pr-7-old:sha0", "stack-pr-77-web:sha1", "stack-web:sha1"} {
		inv.records = append(inv.records, docker.ImageRecord{ID: "id-" + tag, Tags: []string{tag}, Instance: "me", Labels: map[string]string{docker.ImageBuiltLabel: "me"}})
	}
	inv.records = append(inv.records, docker.ImageRecord{ID: "loaded", Tags: []string{"stack-pr-7-loaded:1"}, Instance: "me"})
	rt.imageInventory = func(string) (docker.ImageInventory, error) { return inv, nil }
	return rt, db, gs, b, inv, repo
}

func TestComposePreviewBuildsPullRequestCode(t *testing.T) {
	rt, db, gs, b, inv, repo := newPreviewBuildRouter(t)
	ctx := context.Background()
	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatal(err)
	}
	web.Env = map[string]string{"PROD_VALUE": "prod-value-not-real"}
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatal(err)
	}
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    build:\n      context: .\n      args: [PROD_VALUE, \"A=${PROD_VALUE:-none}\", \"PR=${PR_NUMBER}\"]\n")

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK {
		t.Fatalf("open = %d %q", status, msg)
	}
	if len(b.reqs) != 1 {
		t.Fatalf("builds = %+v", b.reqs)
	}
	r := b.reqs[0]
	if r.ImageRepo != "stack-pr-7-web" || r.CommitSHA != "sha1" || !r.Preview || r.Service.Build.BaseDirectory != "docker" {
		t.Fatalf("request = %+v", r)
	}
	if args := r.Service.Build.Args; len(args) != 2 || args["A"] != "none" || args["PR"] != "7" {
		t.Fatalf("build args = %v, want no production value", args)
	}
	got, err := db.GetDesiredService(ctx, "stack-pr-7-web")
	if err != nil || got.Image != "stack-pr-7-web:sha1" || got.LocalImageID() == "" {
		t.Fatalf("preview = %+v, %v", got, err)
	}

	if status, msg := stackPullRequest(t, rt, gs, "closed"); status != http.StatusOK {
		t.Fatalf("close = %d %q", status, msg)
	}
	slices.Sort(inv.removed)
	if want := []string{"stack-pr-7-old:sha0", "stack-pr-7-web:sha1"}; !slices.Equal(inv.removed, want) {
		t.Fatalf("removed images = %v, want %v", inv.removed, want)
	}
}

func TestComposePreviewBuildRefusals(t *testing.T) {
	rt, db, gs, b, _, repo := newPreviewBuildRouter(t)
	ctx := context.Background()
	deployPR := func(body string) error {
		writeRepo(t, repo, "compose.yml", body)
		_, _, err := rt.deployPreviewCompose(ctx, "stack", "stack-pr-7", gs, repo, "", previewEnvVars{PRNumber: 7, HeadSHA: "sha1", Policy: store.PreviewAppSettings{AppName: "stack"}})
		return err
	}
	owner := func(name string) string {
		o, err := db.ImageRepoOwner(ctx, normalizeImageRepo(name))
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	two := "services:\n  api:\n    build: .\n  web:\n    build: .\n"

	// Another app already builds to one of the repos: nothing is built and no claim stays.
	if _, err := db.ClaimImageRepo(ctx, normalizeImageRepo("stack-pr-7-web"), "holder"); err != nil {
		t.Fatal(err)
	}
	if err := deployPR(two); err == nil || !strings.Contains(err.Error(), "already used by another app") || len(b.reqs) != 0 || owner("stack-pr-7-api") != "" {
		t.Fatalf("foreign repo = %v, builds %d", err, len(b.reqs))
	}
	if err := db.ReleaseImageRepos(ctx, "holder"); err != nil {
		t.Fatal(err)
	}

	b.fail = errors.New("exit code 1")
	if err := deployPR(two); err == nil || owner("stack-pr-7-api") != "" || owner("stack-pr-7-web") != "" {
		t.Fatalf("failed build = %v, claims stayed", err)
	}
	b.fail = nil

	// The production image was built here, so a pull request may not run it under any spelling.
	id := "sha256:" + strings.Repeat("a", 64)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "stack-web", AppID: "stack", Image: "stack-web:prod", ImageID: id, ImageIDRef: "stack-web:prod", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for _, image := range []string{"stack-web:prod", "docker.io/library/stack-web:prod", "stack-web@" + id, id} {
		if err := deployPR("services:\n  web:\n    image: \"" + image + "\"\n"); err == nil || !strings.Contains(err.Error(), "preview may not run") {
			t.Errorf("image %q = %v", image, err)
		}
	}
	if err := deployPR("services:\n  web:\n    image: nginx:1.27\n"); err != nil {
		t.Errorf("registry image refused: %v", err)
	}
}

func TestPreviewRefusesUnownedLocalImages(t *testing.T) {
	rt, db, _, _, inv, _ := newPreviewBuildRouter(t)
	ctx := context.Background()
	digest := "sha256:" + strings.Repeat("b", 64)
	label := map[string]string{docker.ImageBuiltLabel: "true"}
	inv.records = append(inv.records, docker.ImageRecord{ID: digest, Tags: []string{"levelrail/stack:abc"}, Labels: label})
	remote := &fakeImageInventory{records: []docker.ImageRecord{{ID: "far", Tags: []string{"levelrail/far:1"}, Labels: label}}}
	rt.imageInventory = func(node string) (docker.ImageInventory, error) {
		switch node {
		case "":
			return inv, nil
		case "n1":
			return remote, nil
		}
		return nil, errors.New("node offline")
	}
	if _, err := db.ClaimImageRepo(ctx, normalizeImageRepo("stack-pr-7-web"), "stack-pr-7-web"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		image, node string
		refused     bool
	}{
		{"3f2a9c1b2d3e", "", true},
		{"docker.io/library/3f2a9c1b2d3e", "", true},
		{strings.Repeat("a", 64), "", true},
		{"localhost/base:1", "", true},
		{"levelrail/stack:abc", "", true},
		{"docker.io/levelrail/stack:abc", "", true},
		{"levelrail/stack@" + digest, "", true},
		{"stack-pr-77-web:sha1", "", true},
		{"levelrail/far:1", "n1", true},
		{"nginx:1.27", "gone", true},
		{"stack-pr-7-web:sha1", "", false},
		{"levelrail/stack:other", "", false},
		{"nginx:1.27", "n1", false},
	} {
		services := []store.DesiredService{{Name: "stack-pr-7-web", Image: tc.image}}
		err := rt.refuseLocalImagesOfOthers(ctx, "stack-pr-7", services, map[string]string{"stack-pr-7-web": tc.node})
		if (err != nil) != tc.refused {
			t.Errorf("image %q on %q = %v, want refused %v", tc.image, tc.node, err, tc.refused)
		}
	}
	// A pull request pipeline owns nothing, not even a preview's image.
	if err := rt.PullRequestImageCheck()(ctx, "stack-pr-7-web:sha1"); err == nil {
		t.Error("pipeline build on a preview image was allowed")
	}
}

func TestComposePreviewHeldForkBuildsNothing(t *testing.T) {
	rt, _, gs, b, _, repo := newPreviewBuildRouter(t)
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    build: .\n")
	ev := webhook.PullRequestEvent{Action: webhook.PullRequestOpened, Number: 7, HeadSHA: "sha1", HeadRef: "patch", BaseRef: "main", HeadRepoFullName: "someone/fork", BaseRepoFullName: "acme/stack"}
	status, msg := rt.handlePullRequestWebhookEvent(context.Background(), "stack", gs, ev)
	if status != http.StatusOK || !strings.Contains(msg, "needs operator approval") || len(b.reqs) != 0 {
		t.Fatalf("held fork = %d %q, builds %d", status, msg, len(b.reqs))
	}
}

func TestComposePreviewChecksBaseImages(t *testing.T) {
	rt, db, gs, b, _, repo := newPreviewBuildRouter(t)
	ctx := context.Background()
	id := "sha256:" + strings.Repeat("a", 64)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "stack-web", AppID: "stack", Image: "stack-web:prod", ImageID: id, ImageIDRef: "stack-web:prod", Port: 80}); err != nil {
		t.Fatal(err)
	}
	writeRepo(t, repo, "compose.yml", "services:\n  web:\n    build: .\n")
	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK || len(b.reqs) != 1 || b.reqs[0].CheckBaseImage == nil {
		t.Fatalf("open = %d %q, builds %+v", status, msg, b.reqs)
	}
	check := b.reqs[0].CheckBaseImage
	if err := check(ctx, "docker.io/library/stack-web:prod"); err == nil || !strings.Contains(err.Error(), "may not run or build on") {
		t.Errorf("production image = %v, want a refusal", err)
	}
	if err := check(ctx, "golang:1.27"); err != nil {
		t.Errorf("registry image = %v", err)
	}
}

// closingBuilder closes the pull request while its first image builds.
type closingBuilder struct {
	*imageBuilder
	onBuild func()
}

func (b *closingBuilder) BuildService(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (deploy.ImageResolution, error) {
	res, err := b.imageBuilder.BuildService(ctx, req, progress)
	if len(b.reqs) == 1 {
		b.onBuild()
	}
	return res, err
}

func TestComposePreviewClosedWhileBuildingIsNotDeployed(t *testing.T) {
	rt, db, gs, b, _, repo := newPreviewBuildRouter(t)
	ctx := context.Background()
	writeRepo(t, repo, "compose.yml", "services:\n  api:\n    build: .\n  web:\n    build: .\n")
	closed := make(chan int, 1)
	rt.builder = &closingBuilder{imageBuilder: b, onBuild: func() {
		row, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "stack", 7)
		if err != nil {
			t.Error(err)
			return
		}
		if status, _ := rt.teardownIdlePreviewRecord(ctx, *row, "idle"); status != http.StatusConflict {
			t.Errorf("automatic teardown during a build = %d, want 409", status)
		}
		go func() {
			status, _ := rt.teardownPreviewRecord(ctx, *row)
			closed <- status
		}()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if _, waiting := rt.previewClosing.Load(row.ID); waiting {
				return
			}
		}
		t.Error("the teardown never started")
	}}

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK || !strings.Contains(msg, "closed or moved") || len(b.reqs) != 1 {
		t.Fatalf("open = %d %q, builds %d, want the deploy dropped after one build", status, msg, len(b.reqs))
	}
	if status := <-closed; status != http.StatusOK {
		t.Fatalf("teardown = %d", status)
	}
	if _, err := db.GetDesiredService(ctx, "stack-pr-7-web"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("service after close = %v, want none", err)
	}
	if _, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "stack", 7); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		t.Errorf("row after close = %v, want none", err)
	}
}

func TestEveryPreviewBuildChecksBaseImages(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	id := "sha256:" + strings.Repeat("a", 64)
	for _, name := range []string{"web", "other"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: name + ":prod", ImageID: id, ImageIDRef: name + ":prod", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	fb := &fakeBuilder{tag: "img:sha"}
	rt.builder = fb
	vars := previewEnvVars{PRNumber: 7, Branch: "feat"}
	refuses := func(path string, check func(context.Context, string) error) {
		t.Helper()
		if check == nil {
			t.Fatalf("%s preview builds without an image check", path)
		}
		if err := check(ctx, "other:prod"); err == nil || !strings.Contains(err.Error(), "may not run or build on") {
			t.Errorf("%s preview on another app's image = %v, want a refusal", path, err)
		}
	}
	_, _, err := rt.deployPreviewSingle(ctx, "web", "web-pr-7", store.GitSource{ServiceName: "web", BuildType: spec.BuildDockerfile}, t.TempDir(), "sha7", "", vars)
	t.Logf("single: %v", err)
	refuses("single", fb.lastReq.CheckBaseImage)
	fb.lastReq = deploy.Request{}
	_, _, err = rt.deployPreviewStatic(ctx, "web", "web-pr-7", store.GitSource{ServiceName: "web", BuildType: spec.BuildStatic}, t.TempDir(), "sha7", "", store.PreviewAppSettings{})
	t.Logf("static: %v", err)
	refuses("static", fb.lastReq.CheckBaseImage)
	_, _, err = rt.deployPreviewMulti(ctx, "web", "web-pr-7", store.GitSource{Services: map[string]spec.Service{"web": {}}}, t.TempDir(), "sha7", "", vars)
	t.Logf("multi: %v", err)
	refuses("multi", fb.lastMultiReq.CheckBaseImage)
}
