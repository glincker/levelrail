package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/runtimesettings"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const imageJobTestDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// imageJobResolver answers for registry images; a name with "local" exists only on the server.
type imageJobResolver struct{}

func (imageJobResolver) ResolveImage(_ context.Context, ref string, _ *docker.RegistryAuth, _ bool) (docker.ResolvedImage, error) {
	if strings.Contains(ref, "missing") {
		return docker.ResolvedImage{}, docker.ErrImageNotFound
	}
	if strings.Contains(ref, "local") {
		return docker.ResolvedImage{Ref: ref, LocalID: "sha256:local"}, nil
	}
	return docker.ResolvedImage{Ref: docker.PinImageRef(ref, imageJobTestDigest), Digest: imageJobTestDigest}, nil
}

// imageJobFakeRuntime holds containers by name. A job runs until it is stopped or finish is called.
type imageJobFakeRuntime struct {
	docker.Runtime
	mu         sync.Mutex
	containers map[string]*imageJobFakeContainer
	removeErr  error
}

type imageJobFakeContainer struct {
	spec docker.ContainerSpec
	done chan struct{}
	exit int
}

func (f *imageJobFakeRuntime) get(name string) *imageJobFakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.containers[name]
}

func (f *imageJobFakeRuntime) EnsureNetwork(context.Context, string) (string, error) { return "", nil }
func (f *imageJobFakeRuntime) RemoveNetwork(context.Context, string) error           { return nil }
func (f *imageJobFakeRuntime) Start(context.Context, string) error                   { return nil }

func (f *imageJobFakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[spec.Name] = &imageJobFakeContainer{spec: spec, done: make(chan struct{})}
	return spec.Name, nil
}

func (f *imageJobFakeRuntime) finish(name string, exit int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.containers[name]
	c.exit = exit
	close(c.done)
}

func (f *imageJobFakeRuntime) Stop(_ context.Context, id string, _ time.Duration) error {
	f.finish(id, 143)
	return nil
}

func (f *imageJobFakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if f.get(name) == nil {
		return nil, nil
	}
	return &docker.ContainerState{ID: name, Name: name}, nil
}

func (f *imageJobFakeRuntime) InspectExitState(_ context.Context, name string) (*docker.ExitState, error) {
	c := f.get(name)
	if c == nil {
		return nil, nil
	}
	select {
	case <-c.done:
		return &docker.ExitState{ExitCode: c.exit}, nil
	default:
		return &docker.ExitState{Running: true}, nil
	}
}

func (f *imageJobFakeRuntime) Remove(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeErr != nil {
		return f.removeErr
	}
	delete(f.containers, id)
	return nil
}

func (f *imageJobFakeRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.ContainerState
	for name, c := range f.containers {
		if strings.HasPrefix(name, prefix) {
			out = append(out, docker.ContainerState{ID: name, Name: name, Labels: c.spec.Labels})
		}
	}
	return out, nil
}

func (f *imageJobFakeRuntime) Logs(ctx context.Context, id string, _ bool, _ time.Time) (<-chan docker.LogLine, <-chan error) {
	out, errs, c := make(chan docker.LogLine), make(chan error, 1), f.get(id)
	go func() {
		defer close(out)
		for _, v := range []string{c.spec.Env["PLAIN"], c.spec.Env["TOKEN"]} {
			out <- docker.LogLine{Stream: "stdout", Message: "value " + v}
		}
		select {
		case <-c.done:
		case <-ctx.Done():
		}
	}()
	return out, errs
}

type imageJobFixture struct {
	*teamFixture
	runtime *imageJobFakeRuntime
}

func newImageJobFixture(t *testing.T) *imageJobFixture {
	t.Helper()
	f := &imageJobFixture{teamFixture: newTeamFixture(t), runtime: &imageJobFakeRuntime{containers: map[string]*imageJobFakeContainer{}}}
	f.rt.execRuntime = func(string) (docker.Runtime, error) { return f.runtime, nil }
	f.rt.imageResolver, f.rt.deploySafety = imageJobResolver{}, f.db
	return f
}

func (f *imageJobFixture) do(t *testing.T, role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(f.cookies[role])
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func (f *imageJobFixture) start(t *testing.T, body string) imageJobResource {
	t.Helper()
	rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, "/api/v1/projects/"+projA+"/image-jobs", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	return f.decode(t, rec)
}

func (f *imageJobFixture) decode(t *testing.T, rec *httptest.ResponseRecorder) imageJobResource {
	t.Helper()
	var out imageJobResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

func (f *imageJobFixture) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (f *imageJobFixture) set(t *testing.T, key, value string) {
	t.Helper()
	if _, err := f.rt.runtimeSettings.Set(context.Background(), key, json.RawMessage(value), "test"); err != nil {
		t.Fatal(err)
	}
}

func TestImageJobRunsAndHidesSecrets(t *testing.T) {
	f := newImageJobFixture(t)
	const secret = "s3cr3t-value-123"
	job := f.start(t, `{"image":"alpine:3","command":["sh","-c","login --token `+secret+`"],"env":{"PLAIN":"hello"},"secrets":{"TOKEN":"`+secret+`"}}`)
	name := f.rt.imageJobContainer(job.ID)
	f.waitFor(t, "the container", func() bool { return f.runtime.get(name) != nil })
	spec := f.runtime.get(name).spec
	if spec.Image != "alpine:3@"+imageJobTestDigest || spec.Env["TOKEN"] != secret || spec.Labels[imageJobLabel] != job.ID {
		t.Fatalf("spec = %+v", spec)
	}
	f.runtime.finish(name, 3)
	path := "/api/v1/projects/" + projA + "/image-jobs/" + job.ID
	var got imageJobResource
	f.waitFor(t, "the result", func() bool {
		got = f.decode(t, f.do(t, store.TeamRoleOwner, http.MethodGet, path, ""))
		return got.FinishedAt != ""
	})
	if got.Status != store.ImageJobFailed || got.ExitCode == nil || *got.ExitCode != 3 {
		t.Fatalf("result = %+v", got)
	}
	if f.runtime.get(name) != nil {
		t.Error("the container is still there")
	}

	row, err := f.db.GetImageJob(context.Background(), projA, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.Output, "value hello") || strings.Contains(row.Output+row.Command+row.Reason, secret) {
		t.Errorf("stored row = %+v", row)
	}
	// A viewer sees the result, never the output.
	viewer := f.decode(t, f.do(t, store.TeamRoleViewer, http.MethodGet, path, ""))
	if viewer.Command != "" || !viewer.CommandWithheld {
		t.Errorf("viewer command = %+v", viewer)
	}
	if rec := f.do(t, store.TeamRoleViewer, http.MethodGet, "/api/v1/projects/"+projA+"/image-jobs", ""); strings.Contains(rec.Body.String(), "login --token") || !strings.Contains(rec.Body.String(), `"command_withheld":true`) {
		t.Errorf("viewer list = %s", rec.Body.String())
	}
	if viewer.Output != "" || !viewer.OutputWithheld {
		t.Errorf("viewer = %+v", viewer)
	}
	if rec := f.do(t, store.TeamRoleViewer, http.MethodGet, "/api/v1/projects/"+projA+"/image-jobs", ""); !strings.Contains(rec.Body.String(), job.ID) || strings.Contains(rec.Body.String(), "value hello") {
		t.Errorf("list = %d %s", rec.Code, rec.Body.String())
	}
}

func TestImageJobRefusals(t *testing.T) {
	f := newImageJobFixture(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.db.SaveEnvironment(ctx, store.Environment{ID: "env_locked", ProjectID: projA, Name: "locked", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}))
	must(f.db.SaveEnvironment(ctx, store.Environment{ID: "env_frozen", ProjectID: projA, Name: "frozen", CreatedAt: "2026-10-01T00:00:00Z"}))
	now := time.Now().UTC()
	must(f.db.SaveDeployFreeze(ctx, store.DeployFreeze{ID: "frz", Name: "holiday", Kind: store.FreezeKindOnce, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour),
		Timezone: "UTC", Scope: store.FreezeScopeEnv, Environment: "env_frozen", Enabled: true, CreatedAt: now}))
	f.set(t, runtimesettings.KeyImageJobsMaxMemoryLimitMB, "1024")

	for _, tt := range []struct {
		name, role, project, body string
		want                      int
	}{
		{"viewer", store.TeamRoleViewer, projA, `{"image":"alpine"}`, http.StatusForbidden},
		{"other team", store.TeamRoleDeveloper, projB, `{"image":"alpine"}`, http.StatusNotFound},
		{"no image", store.TeamRoleDeveloper, projA, `{}`, http.StatusBadRequest},
		{"bad image", store.TeamRoleDeveloper, projA, `{"image":"Not An Image"}`, http.StatusBadRequest},
		{"missing image", store.TeamRoleDeveloper, projA, `{"image":"missing"}`, http.StatusUnprocessableEntity},
		{"image only on the server", store.TeamRoleDeveloper, projA, `{"image":"local/app:1"}`, http.StatusUnprocessableEntity},
		{"other team's environment", store.TeamRoleDeveloper, projA, `{"image":"alpine","environment_id":"` + envB + `"}`, http.StatusBadRequest},
		{"protected environment", store.TeamRoleOwner, projA, `{"image":"alpine","environment_id":"env_locked"}`, http.StatusConflict},
		{"frozen environment", store.TeamRoleOwner, projA, `{"image":"alpine","environment_id":"env_frozen"}`, http.StatusLocked},
		{"too much memory", store.TeamRoleDeveloper, projA, `{"image":"alpine","memory_limit_mb":2048}`, http.StatusBadRequest},
		{"secret too short to hide", store.TeamRoleDeveloper, projA, `{"image":"alpine","secrets":{"PIN":"1234"}}`, http.StatusBadRequest},
		{"unknown credential", store.TeamRoleDeveloper, projA, `{"image":"alpine","registry_credential":"nope"}`, http.StatusBadRequest},
	} {
		if rec := f.do(t, tt.role, http.MethodPost, "/api/v1/projects/"+tt.project+"/image-jobs", tt.body); rec.Code != tt.want {
			t.Errorf("%s = %d %s, want %d", tt.name, rec.Code, rec.Body.String(), tt.want)
		}
	}
	if rows, err := f.db.ListImageJobs(ctx, projA); err != nil || len(rows) != 0 || len(f.runtime.containers) != 0 {
		t.Fatalf("a refused job left %d rows and %d containers, err %v", len(rows), len(f.runtime.containers), err)
	}
}

func TestImageJobBuiltInRegistryImageNeedsAppAccess(t *testing.T) {
	f := newImageJobFixture(t)
	f.rt.registry = imageJobRegistry{RegistryStore: f.rt.registry}
	ctx := context.Background()
	for repo, app := range map[string]string{"registry.test/a": appA, "registry.test/b": appB} {
		if owner, err := f.db.ClaimImageRepo(ctx, repo, app); err != nil || owner != app {
			t.Fatalf("claim = %q, %v", owner, err)
		}
	}
	for image, want := range map[string]int{
		"registry.test/a:1": http.StatusAccepted, "registry.test/b:1": http.StatusForbidden, "registry.test/unknown:1": http.StatusForbidden,
	} {
		rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, "/api/v1/projects/"+projA+"/image-jobs", `{"image":"`+image+`"}`)
		if rec.Code != want {
			t.Errorf("%s = %d %s, want %d", image, rec.Code, rec.Body.String(), want)
		}
		if rec.Code == http.StatusAccepted {
			f.cancelAndWait(t, f.decode(t, rec).ID)
		}
	}
}

type imageJobRegistry struct{ RegistryStore }

func (imageJobRegistry) GetRegistrySettings(context.Context) (store.RegistrySettings, error) {
	return store.RegistrySettings{Enabled: true, Host: "registry.test"}, nil
}

func (f *imageJobFixture) cancelAndWait(t *testing.T, id string) {
	t.Helper()
	path := "/api/v1/projects/" + projA + "/image-jobs/" + id
	if rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, path+"/cancel", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	f.waitFor(t, "the cancel", func() bool {
		row, err := f.db.GetImageJob(context.Background(), projA, id)
		return err == nil && row.Status == store.ImageJobCancelled && !imageJobRuns.holds(id)
	})
}

func TestImageJobCapAndCancel(t *testing.T) {
	f := newImageJobFixture(t)
	f.set(t, runtimesettings.KeyImageJobsMaxConcurrent, "1")
	job := f.start(t, `{"image":"alpine"}`)
	path := "/api/v1/projects/" + projA + "/image-jobs"
	if rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, path, `{"image":"alpine"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second job = %d %s, want 429", rec.Code, rec.Body.String())
	}
	// The same job id through another project of the team is unknown there.
	if rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, "/api/v1/projects/"+projA2+"/image-jobs/"+job.ID+"/cancel", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("cancel through another project = %d", rec.Code)
	}
	if rec := f.do(t, store.TeamRoleViewer, http.MethodPost, path+"/"+job.ID+"/cancel", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer cancel = %d", rec.Code)
	}
	f.cancelAndWait(t, job.ID)
	if rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, path+"/"+job.ID+"/cancel", ""); rec.Code != http.StatusConflict {
		t.Fatalf("cancel again = %d, want 409", rec.Code)
	}
	if len(f.runtime.containers) != 0 {
		t.Fatalf("containers left: %d", len(f.runtime.containers))
	}
}

func TestRecoverImageJobs(t *testing.T) {
	f := newImageJobFixture(t)
	ctx := context.Background()
	js := imageJobStore(f.db)
	instance, err := f.rt.debugCopyInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	put := func(id string, labels map[string]string) string {
		name := f.rt.imageJobContainer(id)
		if _, err := f.runtime.Create(ctx, docker.ContainerSpec{Name: name, Labels: labels}); err != nil {
			t.Fatal(err)
		}
		return name
	}
	row := store.ImageJob{ID: "ij_cut", ProjectID: projA, Image: "alpine", ImageRef: "alpine", Status: store.ImageJobRunning, CreatedAt: "2026-10-01T00:00:00.000Z"}
	if err := js.CreateImageJob(ctx, row, 10); err != nil {
		t.Fatal(err)
	}
	cut := put("ij_cut", imageJobLabels("ij_cut", instance))
	orphan := put("ij_orphan", imageJobLabels("ij_orphan", instance))
	foreign := put("ij_foreign", map[string]string{imageJobLabel: "ij_foreign", appspec.InstanceLabelKey: "another-instance"})

	f.runtime.removeErr = errors.New("engine busy")
	if err := f.rt.recoverImageJobs(ctx, js); err == nil {
		t.Fatal("recovery reported success while the container could not be removed")
	}
	if got, _ := js.GetImageJob(ctx, projA, "ij_cut"); got.FinishedAt != "" {
		t.Fatalf("job closed while its container may still run: %+v", got)
	}
	f.runtime.removeErr = nil
	if err := f.rt.recoverImageJobs(ctx, js); err != nil {
		t.Fatal(err)
	}
	if got, _ := js.GetImageJob(ctx, projA, "ij_cut"); got.Status != store.ImageJobInterrupted || got.FinishedAt == "" {
		t.Fatalf("recovered job = %+v", got)
	}
	if f.runtime.get(cut) != nil || f.runtime.get(orphan) != nil || f.runtime.get(foreign) == nil {
		t.Fatalf("containers after recovery = %v, want only the one of the other instance", f.runtime.containers)
	}
}

type failingPolicyList struct{ PolicyStore }

func (failingPolicyList) ListPoliciesForPrincipal(context.Context, string, string) ([]store.Policy, error) {
	return nil, errors.New("injected policy failure")
}

func TestImageJobOutputNeedsReadSensitiveOnTheProject(t *testing.T) {
	f := newImageJobFixture(t)
	ctx := context.Background()
	dual := f.members[store.TeamRoleDeveloper]
	if err := f.db.AddTeamMember(ctx, teamB, dual.ID, store.TeamRoleViewer); err != nil {
		t.Fatal(err)
	}
	for project, id := range map[string]string{projA: "ij_out_a", projA2: "ij_out_a2", projB: "ij_out_b"} {
		row := store.ImageJob{ID: id, ProjectID: project, Image: "alpine", ImageRef: "alpine", Status: store.ImageJobSucceeded, Output: "private line",
			CreatedAt: "2026-10-01T00:00:00.000Z", FinishedAt: "2026-10-01T00:00:01.000Z"}
		if err := f.db.CreateImageJob(ctx, row, 10); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_out", Name: "no output", Document: `{"Statement":[{"Effect":"Deny","Action":["read:sensitive"],"Resource":["project:` + projA2 + `"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_out", "pol_out", store.PrincipalTypeUser, dual.ID); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, project, id string
		shown             bool
	}{
		{"developer in this team", projA, "ij_out_a", true},
		{"viewer in the other team", projB, "ij_out_b", false},
		{"explicit deny on the project", projA2, "ij_out_a2", false},
	} {
		rec := f.do(t, store.TeamRoleDeveloper, http.MethodGet, "/api/v1/projects/"+tt.project+"/image-jobs/"+tt.id, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", tt.name, rec.Code, rec.Body.String())
		}
		if got := f.decode(t, rec); (got.Output != "") != tt.shown || got.OutputWithheld == tt.shown {
			t.Errorf("%s: output %q, withheld %v, want shown %v", tt.name, got.Output, got.OutputWithheld, tt.shown)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(f.cookies[store.TeamRoleDeveloper])
	if !f.rt.imageJobOutputAllowed(req, projA) {
		t.Fatal("output refused before the failure was injected")
	}
	f.rt.policies = failingPolicyList{f.rt.policies}
	if f.rt.imageJobOutputAllowed(req, projA) {
		t.Error("output allowed although the check failed")
	}
}

func (f *imageJobFixture) stop(t *testing.T, id string) {
	t.Helper()
	imageJobRuns.cancel(id)
	f.waitFor(t, "the job to stop", func() bool { return !imageJobRuns.holds(id) })
}

func TestImageJobQuotaCountsRunningJobs(t *testing.T) {
	for _, tt := range []struct{ name, scope, scopeID, firstEnv, second, secondEnv string }{
		{"project", quota.ScopeProject, projA, "", projA, ""},
		{"team across projects", quota.ScopeTeam, teamA, "", projA2, ""},
		{"environment", quota.ScopeEnvironment, envA, envA, projA, envA},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newImageJobFixture(t)
			ctx := context.Background()
			if err := f.db.SetQuota(ctx, tt.scope, tt.scopeID, quota.Amounts{MemoryBytes: 500 << 20}); err != nil {
				t.Fatal(err)
			}
			body := func(env string) string {
				return `{"image":"alpine","memory_limit_mb":300,"environment_id":"` + env + `"}`
			}
			first := f.start(t, body(tt.firstEnv))
			path := "/api/v1/projects/" + tt.second + "/image-jobs"
			rec := f.do(t, store.TeamRoleDeveloper, http.MethodPost, path, body(tt.secondEnv))
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "300 MB of 500 MB used, 300 MB more requested") {
				t.Errorf("second job = %d %s, want 409 naming what the first one uses", rec.Code, rec.Body.String())
			}
			// An app competes for the same memory as the job.
			release, denial, err := f.rt.admitQuotaEnv(ctx, tt.second, tt.secondEnv, store.ResourceOwner{}, quota.Amounts{Apps: 1, MemoryBytes: 300 << 20})
			release()
			if err != nil || denial == nil {
				t.Errorf("app next to the job: denial %v, err %v, want a denial", denial, err)
			}
			f.stop(t, first.ID)
			rec = f.do(t, store.TeamRoleDeveloper, http.MethodPost, path, body(tt.secondEnv))
			if rec.Code != http.StatusAccepted {
				t.Fatalf("after the first job ended = %d %s", rec.Code, rec.Body.String())
			}
			f.stop(t, f.decode(t, rec).ID)
		})
	}
}

func TestImageJobParallelStartsStayInTheTeamQuota(t *testing.T) {
	f := newImageJobFixture(t)
	f.set(t, runtimesettings.KeyImageJobsMaxConcurrent, "20")
	if err := f.db.SetQuota(context.Background(), quota.ScopeTeam, teamA, quota.Amounts{MemoryBytes: 500 << 20}); err != nil {
		t.Fatal(err)
	}
	const attempts = 8
	recs := make([]*httptest.ResponseRecorder, attempts)
	var wg sync.WaitGroup
	for i := range recs {
		project := []string{projA, projA2}[i%2]
		wg.Go(func() {
			recs[i] = f.do(t, store.TeamRoleDeveloper, http.MethodPost, "/api/v1/projects/"+project+"/image-jobs", `{"image":"alpine","memory_limit_mb":300}`)
		})
	}
	wg.Wait()
	accepted := 0
	for _, rec := range recs {
		switch rec.Code {
		case http.StatusAccepted:
			accepted++
			f.stop(t, f.decode(t, rec).ID)
		case http.StatusConflict:
		default:
			t.Errorf("start = %d %s", rec.Code, rec.Body.String())
		}
	}
	if accepted != 1 {
		t.Errorf("%d jobs started, want 1", accepted)
	}
}

func TestImageJobReadsRefusedToRestrictedAgents(t *testing.T) {
	f := newImageJobFixture(t)
	for _, pattern := range []string{"GET /api/v1/projects/{id}/image-jobs", "GET /api/v1/projects/{id}/image-jobs/{jobId}"} {
		req := agentRequest{Ability: AbilityRead, Method: http.MethodGet, Pattern: pattern}
		if reason, err := f.rt.agentProductionRefusal(context.Background(), &store.APIToken{AgentID: "agt_x"}, req); err != nil || reason == "" {
			t.Errorf("%s = %q, %v, want a refusal", pattern, reason, err)
		}
	}
}
