package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// fakeAppStore is a hand-written fake for AppStore, the same pattern
// every other fake in this package's tests already follows.
type fakeAppStore struct {
	apps map[string]store.App

	saveAppErr error
	getAppErr  error

	updateServiceAppCalls  []updateServiceAppCall
	updateServiceAppErr    error
	updateServiceAppFailOn string
}

type updateServiceAppCall struct {
	serviceName, appID string
}

func newFakeAppStore() *fakeAppStore {
	return &fakeAppStore{apps: map[string]store.App{}}
}

func (f *fakeAppStore) SaveApp(_ context.Context, a store.App) error {
	if f.saveAppErr != nil {
		return f.saveAppErr
	}
	f.apps[a.Name] = a
	return nil
}

func (f *fakeAppStore) GetAppByName(_ context.Context, name string) (store.App, error) {
	if f.getAppErr != nil {
		return store.App{}, f.getAppErr
	}
	a, ok := f.apps[name]
	if !ok {
		return store.App{}, store.ErrAppNotFound
	}
	return a, nil
}

func (f *fakeAppStore) UpdateServiceApp(_ context.Context, serviceName, appID string) error {
	f.updateServiceAppCalls = append(f.updateServiceAppCalls, updateServiceAppCall{serviceName, appID})
	if f.updateServiceAppFailOn != "" && serviceName == f.updateServiceAppFailOn {
		return f.updateServiceAppErr
	}
	return nil
}

func multiServices() map[string]spec.Service {
	return map[string]spec.Service{
		"web":    {Build: spec.Build{Type: spec.BuildDockerfile, Path: "./web/Dockerfile"}, Port: 3000},
		"worker": {Build: spec.Build{Type: spec.BuildDockerfile, Path: "./worker/Dockerfile"}, Port: 4000},
	}
}

func TestDeploySpec_TwoServices_CreatesAppAndLinksBoth(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()

	p := New(builder, svcStore, WithAppStore(apps))

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: multiServices(), SourceDir: "/src", CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	assertTwoServiceOutcomes(t, outcomes)

	app, ok := apps.apps["myapp"]
	if !ok {
		t.Fatal("no app row named myapp was created")
	}
	if app.ID != "myapp" {
		t.Errorf("app.ID = %q, want %q (ID == Name convention)", app.ID, "myapp")
	}
	assertBothServicesLinkedToApp(t, apps, app.ID)

	if svcStore.savedByName["myapp-web"].Image == "" || svcStore.savedByName["myapp-worker"].Image == "" {
		t.Errorf("savedByName = %+v, want both services saved with an image", svcStore.savedByName)
	}
}

func assertTwoServiceOutcomes(t *testing.T, outcomes []ServiceOutcome) {
	t.Helper()
	if len(outcomes) != 2 {
		t.Fatalf("outcomes = %+v, want 2", outcomes)
	}
	// Deterministic, sorted key order: "web" before "worker".
	if outcomes[0].ServiceKey != "web" || outcomes[1].ServiceKey != "worker" {
		t.Errorf("outcomes order = [%s, %s], want [web, worker]", outcomes[0].ServiceKey, outcomes[1].ServiceKey)
	}
	for _, o := range outcomes {
		if o.Err != nil {
			t.Errorf("outcome %+v has an error, want none", o)
		}
	}
	if outcomes[0].ServiceName != "myapp-web" || outcomes[1].ServiceName != "myapp-worker" {
		t.Errorf("ServiceNames = [%s, %s], want [myapp-web, myapp-worker]", outcomes[0].ServiceName, outcomes[1].ServiceName)
	}
}

func assertBothServicesLinkedToApp(t *testing.T, apps *fakeAppStore, appID string) {
	t.Helper()
	if len(apps.updateServiceAppCalls) != 2 {
		t.Fatalf("updateServiceAppCalls = %+v, want 2", apps.updateServiceAppCalls)
	}
	for _, call := range apps.updateServiceAppCalls {
		if call.appID != appID {
			t.Errorf("UpdateServiceApp call %+v, want appID %q", call, appID)
		}
	}
}

func TestDeploySpec_StaticService_NotLinkedAsAService(t *testing.T) {
	apps := newFakeAppStore()
	apps.updateServiceAppFailOn, apps.updateServiceAppErr = "myapp-site", store.ErrServiceNotFound
	staticStore := &fakeStaticSiteStore{}
	p := New(&fakeBuilder{}, &fakeServiceStore{}, WithAppStore(apps), WithStaticSiteStore(staticStore), WithStaticRootDir(t.TempDir()))

	sourceDir := t.TempDir()
	writeTree(t, sourceDir, map[string]string{"dist/index.html": "<h1>hi</h1>"})

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: map[string]spec.Service{"site": staticService("site.example.com")},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if len(outcomes) != 1 || outcomes[0].Err != nil {
		t.Fatalf("outcomes = %+v, want one successful static outcome", outcomes)
	}
	if len(apps.updateServiceAppCalls) != 0 {
		t.Errorf("updateServiceAppCalls = %+v, want none for a static site", apps.updateServiceAppCalls)
	}
	if staticStore.saveCalls != 1 {
		t.Errorf("SaveStaticSite called %d times, want 1", staticStore.saveCalls)
	}
	if staticStore.saved.Owner != "myapp" {
		t.Errorf("site owner = %q, want the app group myapp", staticStore.saved.Owner)
	}
}

// TestDeploySpec_StaticService_OutcomeImageNeverLeaksPath proves a static
// site's ServiceOutcome.Image is the commit it was built from (or the
// literal "static" with none), never deployStatic's own destination
// directory: a caller (API response, CLI table) must never see a server
// filesystem path in a field named "image".
func TestDeploySpec_StaticService_OutcomeImageNeverLeaksPath(t *testing.T) {
	tests := []struct {
		name      string
		commitSHA string
		wantImage string
	}{
		{name: "commit known", commitSHA: "abc123", wantImage: "abc123"},
		{name: "commit unknown", commitSHA: "", wantImage: "static"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps := newFakeAppStore()
			staticStore := &fakeStaticSiteStore{}
			p := New(&fakeBuilder{}, &fakeServiceStore{}, WithAppStore(apps), WithStaticSiteStore(staticStore), WithStaticRootDir(t.TempDir()))

			sourceDir := t.TempDir()
			writeTree(t, sourceDir, map[string]string{"dist/index.html": "<h1>hi</h1>"})

			outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
				AppName: "myapp", Services: map[string]spec.Service{"site": staticService("site.example.com")},
				SourceDir: sourceDir, CommitSHA: tt.commitSHA, ImageRepoBase: "levelrail/myapp",
			}, nil)
			if err != nil {
				t.Fatalf("DeploySpec() error = %v", err)
			}
			if len(outcomes) != 1 || outcomes[0].Err != nil {
				t.Fatalf("outcomes = %+v, want one successful static outcome", outcomes)
			}
			if outcomes[0].Image != tt.wantImage {
				t.Errorf("outcomes[0].Image = %q, want %q", outcomes[0].Image, tt.wantImage)
			}
			if outcomes[0].Image == staticStore.saved.RootDir {
				t.Errorf("outcomes[0].Image = %q, leaks the static site's server filesystem path", outcomes[0].Image)
			}
		})
	}
}

// TestDeploySpec_SingleServiceName tables the SingleServiceName override
// this method's own doc comment describes: used only for a single-service
// request, renaming the sole service instead of "<AppName>-<serviceKey>".
func TestDeploySpec_SingleServiceName(t *testing.T) {
	tests := []struct {
		name              string
		services          map[string]spec.Service
		singleServiceName string
		wantErr           string
		wantServiceName   string
	}{
		{
			name:              "overrides the default name for a static service",
			services:          map[string]spec.Service{"site": staticService()},
			singleServiceName: "myapp",
			wantServiceName:   "myapp",
		},
		{
			name:              "overrides the default name for an ordinary service",
			services:          map[string]spec.Service{"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000}},
			singleServiceName: "myapp",
			wantServiceName:   "myapp",
		},
		{
			name:              "rejected alongside more than one service",
			services:          multiServices(),
			singleServiceName: "myapp",
			wantErr:           "single_service_name",
		},
		{
			name:            "empty override leaves the default <app>-<key> naming",
			services:        map[string]spec.Service{"site": staticService()},
			wantServiceName: "myapp-site",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps := newFakeAppStore()
			p := New(&fakeBuilder{result: &build.Result{Tag: "img:sha"}}, &fakeServiceStore{},
				WithAppStore(apps), WithStaticSiteStore(&fakeStaticSiteStore{}), WithStaticRootDir(t.TempDir()))

			sourceDir := t.TempDir()
			writeTree(t, sourceDir, map[string]string{"dist/index.html": "<h1>hi</h1>"})

			outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
				AppName: "myapp", Services: tt.services, SourceDir: sourceDir, CommitSHA: "sha1",
				ImageRepoBase: "levelrail/myapp", SingleServiceName: tt.singleServiceName,
			}, nil)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("DeploySpec() error = %v", err)
			}
			if len(outcomes) != 1 || outcomes[0].Err != nil {
				t.Fatalf("outcomes = %+v, want one successful outcome", outcomes)
			}
			if outcomes[0].ServiceName != tt.wantServiceName {
				t.Errorf("ServiceName = %q, want %q", outcomes[0].ServiceName, tt.wantServiceName)
			}
		})
	}
}

func TestDeploySpec_ImageTagging_PerServiceRepoSuffix(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "ignored-because-fake-returns-its-own-tag:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: map[string]spec.Service{
			"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
		},
		SourceDir: "/src", CommitSHA: "sha1", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if builder.lastReq.Tag != "levelrail/myapp-web:sha1" {
		t.Errorf("build tag = %q, want %q", builder.lastReq.Tag, "levelrail/myapp-web:sha1")
	}
}

func TestDeploySpec_NoServices_ReturnsError(t *testing.T) {
	builder := &fakeBuilder{}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	_, err := p.DeploySpec(context.Background(), MultiRequest{AppName: "myapp"}, nil)
	if !errors.Is(err, ErrNoServices) {
		t.Fatalf("DeploySpec() error = %v, want ErrNoServices", err)
	}
	if len(apps.apps) != 0 {
		t.Error("an app row was created despite there being nothing to deploy")
	}
}

func TestDeploySpec_NoAppStoreConfigured_Fails(t *testing.T) {
	builder := &fakeBuilder{}
	svcStore := &fakeServiceStore{}
	p := New(builder, svcStore) // no WithAppStore

	_, err := p.DeploySpec(context.Background(), MultiRequest{AppName: "myapp", Services: multiServices()}, nil)
	if err == nil {
		t.Fatal("DeploySpec() error = nil, want a clear failure with no app store configured")
	}
}

// TestDeploySpec_OneServiceBuildFails_OthersStillDeploy is the
// partial-failure test: one service key's build fails, the other still
// deploys successfully. This is the core "one broken resource must not
// block convergence of everything else" guarantee.
func TestDeploySpec_OneServiceBuildFails_OthersStillDeploy(t *testing.T) {
	builder := &failOnPathBuilder{failPath: "/src/worker/Dockerfile", err: errors.New("worker build exploded")}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: multiServices(), SourceDir: "/src", CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() top-level error = %v, want nil: individual failures must be carried per-outcome", err)
	}
	if len(outcomes) != 2 {
		t.Fatalf("outcomes = %+v, want 2", outcomes)
	}

	var webOutcome, workerOutcome ServiceOutcome
	for _, o := range outcomes {
		switch o.ServiceKey {
		case "web":
			webOutcome = o
		case "worker":
			workerOutcome = o
		}
	}

	if webOutcome.Err != nil {
		t.Errorf("web outcome = %+v, want no error (must not be blocked by worker's failure)", webOutcome)
	}
	if webOutcome.Image == "" {
		t.Error("web outcome has no image, want the successful build's tag")
	}
	if workerOutcome.Err == nil {
		t.Error("worker outcome has no error, want the simulated build failure")
	}

	// The app row itself still exists, and the surviving service is
	// still linked to it, even though one sibling failed.
	if _, ok := apps.apps["myapp"]; !ok {
		t.Error("app row myapp was not created despite a partial success")
	}
	if _, ok := svcStore.savedByName["myapp-web"]; !ok {
		t.Error("myapp-web was never saved despite its own build succeeding")
	}
	if _, ok := svcStore.savedByName["myapp-worker"]; ok {
		t.Error("myapp-worker was saved despite its build failing: SaveDesiredService must never run for a failed build")
	}
}

// TestDeploySpec_ReusesExistingApp proves a second deploy under the
// same AppName does not create a second app row: GetAppByName finds the
// existing one, SaveApp is never called again.
func TestDeploySpec_ReusesExistingApp(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "img:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	apps.apps["myapp"] = store.App{ID: "myapp", Name: "myapp", CreatedAt: "t0", UpdatedAt: "t0"}
	p := New(builder, svcStore, WithAppStore(apps))

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: map[string]spec.Service{"web": {Build: spec.Build{Type: spec.BuildDockerfile}}},
		SourceDir: "/src", CommitSHA: "sha2", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if len(outcomes) != 1 || outcomes[0].Err != nil {
		t.Fatalf("outcomes = %+v, want one successful outcome", outcomes)
	}
	if apps.apps["myapp"].CreatedAt != "t0" {
		t.Errorf("app row CreatedAt = %q, want unchanged %q (must reuse, not recreate)", apps.apps["myapp"].CreatedAt, "t0")
	}
}

// TestDeploySpec_ProgressForwardedWithServiceKey proves each service
// key's own progress callback is tagged with that key, so a caller can
// tell which service a given build event belongs to.
func TestDeploySpec_ProgressForwardedWithServiceKey(t *testing.T) {
	builder := &fakeBuilder{result: &build.Result{Tag: "img:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	seenKeys := map[string]bool{}
	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: multiServices(), SourceDir: "/src", CommitSHA: "sha", ImageRepoBase: "levelrail/myapp",
	}, func(serviceKey string, _ build.ProgressEvent) {
		seenKeys[serviceKey] = true
	})
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if !seenKeys["web"] || !seenKeys["worker"] {
		t.Errorf("seenKeys = %+v, want both web and worker", seenKeys)
	}
}

// failOnPathBuilder is a hand-written ImageBuilder fake for the
// one-service-fails scenario: it fails Build only when
// build.Request.DockerfilePath matches failPath, succeeding for every
// other request, so a single DeploySpec call can exercise both outcomes
// without needing two separate Pipelines.
type failOnPathBuilder struct {
	failPath string
	err      error
}

func (f *failOnPathBuilder) Build(_ context.Context, req build.Request, progress func(build.ProgressEvent)) (*build.Result, error) {
	if progress != nil {
		progress(build.ProgressEvent{Step: "fake", Completed: true})
	}
	if req.DockerfilePath == f.failPath {
		return nil, f.err
	}
	return &build.Result{Tag: req.Tag}, nil
}

func (f *failOnPathBuilder) BuildRailpack(_ context.Context, _ build.RailpackRequest, _ func(build.ProgressEvent)) (*build.Result, error) {
	return nil, errors.New("failOnPathBuilder: BuildRailpack not used by this test")
}

// TestDeploySpec_ComposeService_ExpandsIntoRealServices proves the
// integration end to end: a Services map with one build.type: compose
// entry produces real per-compose-service outcomes (never the original
// wrapper key), each going through the exact same fakeBuilder.Build
// call path an ordinary dockerfile service does.
func TestDeploySpec_ComposeService_ExpandsIntoRealServices(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  web:
    build: ./web
    ports:
      - "8080:3000"
  redis:
    image: redis:7
`)

	builder := &fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp",
		Services: map[string]spec.Service{
			"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}},
		},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if len(outcomes) != 2 {
		t.Fatalf("outcomes = %+v, want 2 (one per compose service, not one for the wrapper key)", outcomes)
	}
	for _, o := range outcomes {
		if o.ServiceKey == "stack" {
			t.Errorf("outcome %+v uses the original wrapper key %q, want a real compose service key", o, "stack")
		}
		if o.Err != nil {
			t.Errorf("outcome %+v has an error, want none", o)
		}
	}
	if outcomes[0].ServiceKey != "redis" || outcomes[1].ServiceKey != "web" {
		t.Errorf("outcomes order = [%s, %s], want [redis, web] (sorted)", outcomes[0].ServiceKey, outcomes[1].ServiceKey)
	}
	if svcStore.savedByName["myapp-web"].Image == "" || svcStore.savedByName["myapp-redis"].Image == "" {
		t.Errorf("savedByName = %+v, want both expanded services saved with an image", svcStore.savedByName)
	}
	if got := svcStore.savedByName["myapp-web"].Port; got != 3000 {
		t.Errorf("myapp-web port = %d, want 3000 (from the compose file's own ports:)", got)
	}
}

// TestDeploySpec_ComposeService_DependsOnSurvivesExpansion confirms a
// compose file's depends_on: reaches the saved store.DesiredService
// (internal/reconcile/application.Controller's own dependencyBlock gate
// reads it from there), keyed by the same bare compose service name the
// dependency itself gets saved under, all the way through DeploySpec's
// own fan-out.
func TestDeploySpec_ComposeService_DependsOnSurvivesExpansion(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  web:
    build: ./web
    ports:
      - "8080:3000"
    depends_on:
      - redis
  redis:
    image: redis:7
`)

	builder := &fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp",
		Services: map[string]spec.Service{
			"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}},
		},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	for _, o := range outcomes {
		if o.Err != nil {
			t.Fatalf("outcome %+v has an error, want none", o)
		}
	}

	web := svcStore.savedByName["myapp-web"]
	if len(web.DependsOn) != 1 || web.DependsOn[0] != "redis" {
		t.Errorf("myapp-web.DependsOn = %v, want [redis]", web.DependsOn)
	}
	redis := svcStore.savedByName["myapp-redis"]
	if len(redis.DependsOn) != 0 {
		t.Errorf("myapp-redis.DependsOn = %v, want none", redis.DependsOn)
	}
}

func TestDeploySpec_ShapeServiceRunsAfterComposeExpansion(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  web:
    image: nginx:1.27
    environment:
      SMTP_HOST: smtp.real.example
`)
	svcStore := &fakeServiceStore{}
	p := New(&fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}, svcStore, WithAppStore(newFakeAppStore()))

	if _, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName:   "myapp",
		Services:  map[string]spec.Service{"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}}},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
		ShapeService: func(s *spec.Service) { s.Env = map[string]spec.EnvVar{"SMTP_HOST": {Value: "catcher"}} },
	}, nil); err != nil {
		t.Fatalf("DeploySpec() error = %v", err)
	}
	if got := svcStore.savedByName["myapp-web"].Env["SMTP_HOST"]; got != "catcher" {
		t.Fatalf("SMTP_HOST = %q, want the shaped value", got)
	}
}

// TestDeploySpec_ComposeService_KeyCollision_FailsBeforeAnyWork proves
// expansion happens before ensureApp or any build starts: a compose
// file whose own service key collides with a sibling in the same
// Services map must fail loudly, and must never create an App row or
// attempt a build for either colliding name.
func TestDeploySpec_ComposeService_KeyCollision_FailsBeforeAnyWork(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  web:
    image: nginx:1.27
`)

	builder := &fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp",
		Services: map[string]spec.Service{
			"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}},
			"web":   {Build: spec.Build{Type: spec.BuildDockerfile, Path: "./web/Dockerfile"}, Port: 3000},
		},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err == nil {
		t.Fatal("DeploySpec() error = nil, want a key-collision error")
	}
	if len(apps.apps) != 0 {
		t.Errorf("apps.apps = %+v, want no App row created before a collision is caught", apps.apps)
	}
	if builder.calls != 0 {
		t.Errorf("builder.calls = %d, want 0 (must not build either colliding service)", builder.calls)
	}
}

// TestDeploySpec_ComposeService_ExpandFails_FailsBeforeAnyWork mirrors
// the collision case for the other expansion failure mode: a compose
// file that can't be read at all.
func TestDeploySpec_ComposeService_ExpandFails_FailsBeforeAnyWork(t *testing.T) {
	sourceDir := t.TempDir()

	builder := &fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}
	svcStore := &fakeServiceStore{}
	apps := newFakeAppStore()
	p := New(builder, svcStore, WithAppStore(apps))

	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp",
		Services: map[string]spec.Service{
			"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "does-not-exist.yml"}},
		},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
	}, nil)
	if err == nil {
		t.Fatal("DeploySpec() error = nil, want an error reading the missing compose file")
	}
	if len(apps.apps) != 0 {
		t.Errorf("apps.apps = %+v, want no App row created when expansion fails", apps.apps)
	}
	if builder.calls != 0 {
		t.Errorf("builder.calls = %d, want 0", builder.calls)
	}
}

func writeComposeFixture(t *testing.T, dir, contents string) {
	t.Helper()
	full := filepath.Join(dir, "docker-compose.yml")
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(contents), 0o600); err != nil {
		t.Fatalf("write %q: %v", "docker-compose.yml", err)
	}
}

type memberFakeAppStore struct {
	*fakeAppStore
	members int
}

func (f *memberFakeAppStore) ListServicesByApp(_ context.Context, _ string) ([]store.DesiredService, error) {
	return make([]store.DesiredService, f.members), nil
}

func TestEnsureApp_MemberlessAppOnlyJoinedByOwnProject(t *testing.T) {
	fake := &memberFakeAppStore{fakeAppStore: newFakeAppStore()}
	fake.apps["shop"] = store.App{ID: "shop", Name: "shop", ProjectID: "p1"}
	p := &Pipeline{apps: fake}
	ctx := context.Background()

	if _, err := p.ensureApp(ctx, "shop", "p2", nil); err == nil {
		t.Fatal("foreign project joined a memberless app")
	}
	if id, err := p.ensureApp(ctx, "shop", "p1", nil); err != nil || id != "shop" {
		t.Fatalf("owner project: id=%q err=%v", id, err)
	}
	fake.members = 1
	if _, err := p.ensureApp(ctx, "shop", "p2", nil); err != nil {
		t.Fatalf("app with members keeps the existing join path: %v", err)
	}
}

func TestEnsureApp_LegacyMemberlessAppIsClaimedAndStamped(t *testing.T) {
	fake := &memberFakeAppStore{fakeAppStore: newFakeAppStore()}
	fake.apps["old"] = store.App{ID: "old", Name: "old"}
	p := &Pipeline{apps: fake}

	if id, err := p.ensureApp(context.Background(), "old", "p1", nil); err != nil || id != "old" {
		t.Fatalf("claim: id=%q err=%v", id, err)
	}
	if got := fake.apps["old"].ProjectID; got != "p1" {
		t.Fatalf("project not stamped: %q", got)
	}
	if _, err := p.ensureApp(context.Background(), "old", "p2", nil); err == nil {
		t.Fatal("foreign project joined a stamped memberless app")
	}
}

// racyAppStore adds the insert-or-nothing and conditional claim writes
// under a lock, like the real store's single statements.
type racyAppStore struct {
	*memberFakeAppStore
	mu sync.Mutex
}

func (r *racyAppStore) GetAppByName(ctx context.Context, name string) (store.App, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.memberFakeAppStore.GetAppByName(ctx, name)
}

func (r *racyAppStore) CreateAppIfAbsent(_ context.Context, a store.App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.apps[a.Name]; !ok {
		r.apps[a.Name] = a
	}
	return nil
}

func (r *racyAppStore) ClaimApp(_ context.Context, id, projectID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.apps[id]; ok && a.ProjectID == "" {
		a.ProjectID = projectID
		r.apps[id] = a
	}
	return nil
}

func TestEnsureApp_ConcurrentClaimsOnlyOneProjectWins(t *testing.T) {
	fake := &racyAppStore{memberFakeAppStore: &memberFakeAppStore{fakeAppStore: newFakeAppStore()}}
	fake.apps["x"] = store.App{ID: "x", Name: "x"}
	p := &Pipeline{apps: fake}

	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for _, proj := range []string{"p1", "p2", "p3", "p4"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.ensureApp(context.Background(), "x", proj, nil); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			} else if !errors.Is(err, ErrAppNameTaken) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("winners = %d, want 1", wins)
	}
}

func TestEnsureApp_AuthorizedRetryJoinsMemberlessApp(t *testing.T) {
	fake := &memberFakeAppStore{fakeAppStore: newFakeAppStore()}
	fake.apps["shop"] = store.App{ID: "shop", Name: "shop", ProjectID: "p1"}
	p := &Pipeline{apps: fake}
	ctx := context.Background()

	allow := func(_ context.Context, id string) error {
		if id == "p1" {
			return nil
		}
		return errors.New("outside your teams")
	}
	if _, err := p.ensureApp(ctx, "shop", "", allow); err != nil {
		t.Fatalf("authorized retry without a project: %v", err)
	}
	deny := func(context.Context, string) error { return errors.New("no") }
	if _, err := p.ensureApp(ctx, "shop", "", deny); !errors.Is(err, ErrAppNameTaken) {
		t.Fatalf("want ErrAppNameTaken, got %v", err)
	}
}

func TestDeploySpec_HostPathBindMountGate(t *testing.T) {
	tests := []struct {
		name     string
		hostPath string
		allow    bool
		wantErr  bool
		wantIs   error
	}{
		{"refused without the flag", "/srv/data", false, true, ErrBindMountRefused},
		{"refused when forbidden even with the flag", "/etc", true, true, ErrBindMountPath},
		{"allowed for a valid path with the flag", "/srv/data", true, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder := &fakeBuilder{result: &build.Result{Tag: "x:sha"}}
			apps := newFakeAppStore()
			p := New(builder, &fakeServiceStore{}, WithAppStore(apps))
			svc := spec.Service{Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, Volumes: []spec.Volume{{Path: "/data", HostPath: tt.hostPath}}}
			_, err := p.DeploySpec(context.Background(), MultiRequest{
				AppName: "myapp", Services: map[string]spec.Service{"web": svc}, SourceDir: "/src", CommitSHA: "sha1", ImageRepoBase: "levelrail/myapp", AllowBindMounts: tt.allow,
			}, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, tt.wantIs) {
				t.Errorf("error = %v, want %v", err, tt.wantIs)
			}
			if tt.wantErr && len(apps.apps) != 0 {
				t.Errorf("app row written before refusal")
			}
		})
	}
}

// TestDeploySpec_CheckServices_SeesExpandedNamesAndStopsBeforeWrites checks the hook gets the compose-expanded names and a refusal writes nothing.
func TestDeploySpec_CheckServices_SeesExpandedNamesAndStopsBeforeWrites(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  web:
    build: ./web
  redis:
    image: redis:7
`)
	apps := newFakeAppStore()
	p := New(&fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}, &fakeServiceStore{}, WithAppStore(apps))
	var seen []string
	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName:   "myapp",
		Services:  map[string]spec.Service{"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}}},
		SourceDir: sourceDir, CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
		CheckServices: func(_ context.Context, names []string) error {
			seen = names
			return errors.New("nope")
		},
	}, nil)
	if !errors.Is(err, ErrServicesRefused) {
		t.Fatalf("error = %v, want ErrServicesRefused", err)
	}
	if want := []string{"myapp-redis", "myapp-web"}; !slices.Equal(seen, want) {
		t.Errorf("names = %v, want %v", seen, want)
	}
	if len(apps.apps) != 0 {
		t.Errorf("apps = %v, want no app created", apps.apps)
	}
}

// TestDeploySpec_ApprovedBindMountsDoNotCoverComposeFromRepo checks the approval covers only mounts the caller submitted, never ones a compose file in the checkout adds.
func TestDeploySpec_ApprovedBindMountsDoNotCoverComposeFromRepo(t *testing.T) {
	sourceDir := t.TempDir()
	writeComposeFixture(t, sourceDir, `
services:
  cache:
    image: redis:7
    volumes:
      - /srv/x:/x
`)
	submitted := spec.Service{Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, Volumes: []spec.Volume{{Path: "/data", HostPath: "/srv/data"}}}
	compose := spec.Service{Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}}

	p := New(&fakeBuilder{result: &build.Result{Tag: "x:sha"}}, &fakeServiceStore{}, WithAppStore(newFakeAppStore()))
	_, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: map[string]spec.Service{"web": submitted, "stack": compose}, SourceDir: sourceDir, CommitSHA: "sha1", ImageRepoBase: "levelrail/myapp", AllowBindMounts: true,
	}, nil)
	// Compose expansion refuses host mounts itself; the post-expansion check is the second layer.
	if err == nil || !strings.Contains(err.Error(), "bind-mount volume") {
		t.Fatalf("compose host mount with approval: error = %v, want a bind-mount refusal", err)
	}

	p = New(&fakeBuilder{result: &build.Result{Tag: "x:sha"}}, &fakeServiceStore{}, WithAppStore(newFakeAppStore()))
	if _, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: map[string]spec.Service{"web": submitted}, SourceDir: sourceDir, CommitSHA: "sha1", ImageRepoBase: "levelrail/myapp", AllowBindMounts: true,
	}, nil); err != nil {
		t.Fatalf("submitted literal mount with approval: %v", err)
	}
}

func TestDeploySpec_PreviewDropsRuntimeOptionsProductionKeepsThem(t *testing.T) {
	runtime := &spec.RuntimeOptions{CapAdd: []string{"NET_ADMIN"}, ExtraHosts: []string{"db.internal:10.0.0.9"}, Sysctls: map[string]string{"net.core.somaxconn": "1024"}}
	for _, tc := range []struct {
		name    string
		preview bool
		want    bool
	}{{"preview", true, false}, {"production", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			svcStore := &fakeServiceStore{}
			p := New(&fakeBuilder{result: &build.Result{Tag: "t:sha"}}, svcStore, WithAppStore(newFakeAppStore()))
			_, err := p.DeploySpec(context.Background(), MultiRequest{
				AppName: "myapp", Preview: tc.preview, SourceDir: "/src", CommitSHA: "sha1", ImageRepoBase: "levelrail/myapp",
				Services: map[string]spec.Service{"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, Runtime: runtime}},
			}, nil)
			if err != nil {
				t.Fatalf("DeploySpec() error = %v", err)
			}
			got := svcStore.savedByName["myapp-web"].Runtime
			if kept := got != nil && len(got.CapAdd) == 1 && len(got.ExtraHosts) == 1 && len(got.Sysctls) == 1; kept != tc.want {
				t.Fatalf("stored runtime = %+v, kept = %v, want %v", got, kept, tc.want)
			}
		})
	}
}

type panicBuilder struct{ *fakeBuilder }

func (panicBuilder) Build(context.Context, build.Request, func(build.ProgressEvent)) (*build.Result, error) {
	panic("boom")
}

func TestDeploySpec_TrackServiceAlwaysFinishes(t *testing.T) {
	ok := &fakeBuilder{result: &build.Result{Tag: "x:sha"}}
	for name, tc := range map[string]struct {
		builder  ImageBuilder
		linkFail bool
		wantErr  string
	}{
		"success":     {ok, false, ""},
		"build fails": {&fakeBuilder{err: errors.New("no base image")}, false, "no base image"},
		"link fails":  {ok, true, "link service to app"},
		"panic":       {panicBuilder{ok}, false, "panicked"},
	} {
		t.Run(name, func(t *testing.T) {
			apps := newFakeAppStore()
			if tc.linkFail {
				apps.updateServiceAppFailOn, apps.updateServiceAppErr = "a-web", errors.New("locked")
			}
			finished, events := []error{}, 0
			track := func(ctx context.Context, req Request) ServiceTrack {
				if req.ServiceName != "a-web" {
					t.Errorf("tracked %q", req.ServiceName)
				}
				return ServiceTrack{Ctx: ctx, AttemptID: "at1", Progress: func(build.ProgressEvent) { events++ }, Finish: func(err error) { finished = append(finished, err) }}
			}
			func() {
				defer func() {
					if (recover() != nil) != (name == "panic") {
						t.Error("the panic must reach the caller, and only then")
					}
				}()
				out, err := New(tc.builder, &fakeServiceStore{}, WithAppStore(apps)).DeploySpec(context.Background(), MultiRequest{
					AppName: "a", SourceDir: "/src", CommitSHA: "s", ImageRepoBase: "a", TrackService: track,
					Services: map[string]spec.Service{"web": multiServices()["web"]},
				}, nil)
				if err != nil || len(out) != 1 || (out[0].Err != nil) != (tc.wantErr != "") {
					t.Errorf("outcomes = %+v, %v", out, err)
				}
			}()
			if len(finished) != 1 || (finished[0] == nil) != (tc.wantErr == "") || (finished[0] != nil && !strings.Contains(finished[0].Error(), tc.wantErr)) {
				t.Errorf("finished with %v, want one %q", finished, tc.wantErr)
			}
			if name == "success" && events == 0 {
				t.Error("build progress did not reach the record")
			}
		})
	}
}

func TestDeploySpec_AfterSaveRunsPerService(t *testing.T) {
	svcStore := &fakeServiceStore{}
	p := New(&fakeBuilder{result: &build.Result{Tag: "irrelevant:sha"}}, svcStore, WithAppStore(newFakeAppStore()))
	var saves []int
	outcomes, err := p.DeploySpec(context.Background(), MultiRequest{
		AppName: "myapp", Services: multiServices(), SourceDir: "/src", CommitSHA: "abc123", ImageRepoBase: "levelrail/myapp",
		AfterSave: func(_ context.Context, name string) error {
			if _, saved := svcStore.savedByName[name]; !saved {
				t.Errorf("hook ran before %q was saved", name)
			}
			saves = append(saves, svcStore.saveCalls)
			if name == "myapp-web" {
				return errors.New("hook failed")
			}
			return nil
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The first hook ran while only its own service was saved.
	if !slices.Equal(saves, []int{1, 2}) {
		t.Errorf("saves at each hook = %v, want [1 2]", saves)
	}
	if len(outcomes) != 2 || outcomes[0].Err == nil || outcomes[1].Err != nil {
		t.Errorf("outcomes = %+v, want only the first service failed", outcomes)
	}
}
