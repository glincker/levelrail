package pipeline

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// fakeServices shares the job fake's container table, as one daemon would.
type fakeServices struct {
	*fakeRuntime
	netMu    sync.Mutex
	networks map[string]map[string]string
	health   int
	exited   bool
	volumes  []string
}

func (f *fakeServices) RemoveWithVolumes(ctx context.Context, id string, force bool) error {
	f.netMu.Lock()
	f.volumes = append(f.volumes, id)
	f.netMu.Unlock()
	return f.Remove(ctx, id, force)
}

func (f *fakeServices) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	id, err := f.fakeRuntime.Create(ctx, spec)
	if err == nil {
		f.mu.Lock()
		c := f.containers[id]
		c.Labels, c.Running = spec.Labels, !f.exited
		f.containers[id] = c
		f.mu.Unlock()
	}
	return id, err
}

func (f *fakeServices) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.containers {
		if c.Name == name {
			return &c, nil
		}
	}
	return nil, nil
}

func (f *fakeServices) ExecWithInput(_ context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	return &scriptReader{r: strings.NewReader(""), exit: f.health}, nil
}

func (f *fakeServices) TailLogs(context.Context, string, int) (string, error) {
	return "boot failed\n", nil
}

func (f *fakeServices) EnsureLabeledNetwork(_ context.Context, name string, labels map[string]string) (string, error) {
	f.netMu.Lock()
	defer f.netMu.Unlock()
	f.networks[name] = labels
	return name, nil
}

func (f *fakeServices) ListNetworksByPrefix(_ context.Context, prefix string) ([]docker.NetworkInfo, error) {
	f.netMu.Lock()
	defer f.netMu.Unlock()
	var out []docker.NetworkInfo
	for n, l := range f.networks {
		if strings.HasPrefix(n, prefix) {
			out = append(out, docker.NetworkInfo{Name: n, Labels: l})
		}
	}
	return out, nil
}

func (f *fakeServices) RemoveNetwork(_ context.Context, name string) error {
	f.netMu.Lock()
	defer f.netMu.Unlock()
	delete(f.networks, name)
	return nil
}

func serviceHarness(t *testing.T, h func(string) execResult) (*harness, *fakeServices) {
	t.Helper()
	hs := newHarness(t, h)
	fs := &fakeServices{fakeRuntime: hs.rt, networks: map[string]map[string]string{}}
	hs.e.cfg.Services = fs
	return hs, fs
}

const serviceYAML = `version: 1
jobs:
  test:
    image: golang:1.25
    checkout: false
    services:
      - name: postgres
        image: postgres:17
        env: { POSTGRES_PASSWORD: "${{ secrets.TOKEN }}" }
        health: { command: pg_isready, interval: 5ms, timeout: 100ms }
    steps:
      - run: go test ./...
`

func (f *fakeServices) assertClean(t *testing.T) {
	t.Helper()
	f.netMu.Lock()
	defer f.netMu.Unlock()
	if len(f.networks) != 0 || f.liveContainers() != 0 {
		t.Errorf("left behind: networks=%v containers=%d", f.networks, f.liveContainers())
	}
}

func TestServicesRunAndTearDown(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		exit       int
	}{{"success", store.PipelineStatusSucceeded, 0}, {"step failure", store.PipelineStatusFailed, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			hs, fs := serviceHarness(t, func(string) execResult { return execResult{Exit: tc.exit} })
			r := hs.done(hs.start(hs.save(serviceYAML), StartOptions{}).ID)
			if r.Status != tc.want {
				t.Fatalf("status = %s %q\n%s", r.Status, r.Reason, hs.dump(r.ID))
			}
			if len(fs.created) != 2 {
				t.Fatalf("created %d containers", len(fs.created))
			}
			svc, job := fs.created[0], fs.created[1]
			if svc.Network == nil || svc.Network.Alias != "postgres" || job.Network == nil || job.Network.Name != svc.Network.Name {
				t.Errorf("network: service=%+v job=%+v", svc.Network, job.Network)
			}
			if svc.Env["POSTGRES_PASSWORD"] != "s3cr3t-value" || len(svc.Volumes)+len(svc.BindMounts)+len(svc.CapAdd) != 0 || svc.NetworkMode != "" || !slices.Contains(svc.CapDrop, "NET_RAW") {
				t.Errorf("service spec = %+v", svc)
			}
			if len(fs.volumes) != 1 {
				t.Errorf("services removed with volumes: %v", fs.volumes)
			}
			fs.assertClean(t)
		})
	}
}

func TestServicesUnhealthyOrExitedNamesService(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		health     int
		exited     bool
	}{{"unhealthy", "did not become healthy within 100ms", 2, false}, {"exited", "exited before becoming healthy", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			hs, fs := serviceHarness(t, func(string) execResult { return execResult{} })
			fs.health, fs.exited = tc.health, tc.exited
			r := hs.done(hs.start(hs.save(serviceYAML), StartOptions{}).ID)
			if r.Status != store.PipelineStatusFailed || !strings.Contains(r.Reason, `service "postgres"`) || !strings.Contains(r.Reason, tc.want) {
				t.Fatalf("status = %s %q", r.Status, r.Reason)
			}
			fs.assertClean(t)
		})
	}
}

func TestServicesCancelAndTimeoutTearDown(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"cancel", serviceYAML, store.PipelineStatusCancelled},
		{"timeout", strings.Replace(serviceYAML, "    checkout: false\n", "    checkout: false\n    timeout: 200ms\n", 1), store.PipelineStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hs, fs := serviceHarness(t, func(string) execResult { return execResult{Block: true} })
			id := hs.start(hs.save(tc.yaml), StartOptions{}).ID
			if tc.name == "cancel" {
				hs.until(id, func(store.PipelineRun) bool { return hs.rt.ran("go test") > 0 })
				if err := hs.db.RequestPipelineRunCancel(context.Background(), id); err != nil {
					t.Fatal(err)
				}
			}
			if r := hs.done(id); r.Status != tc.want {
				t.Fatalf("status = %s %q", r.Status, r.Reason)
			}
			hs.e.Wait()
			fs.assertClean(t)
		})
	}
}

func TestServicesRefused(t *testing.T) {
	jd := &Job{Services: []Service{{Name: "db", Image: "x"}}}
	e := New(Config{Services: &fakeServices{}, IsLocalNode: func(id string) bool { return id == "me" }})
	t.Cleanup(e.Close)
	for _, tc := range []struct {
		isolation, node string
		want            error
	}{
		{store.PipelineIsolationFork, "", errServicesUntrusted},
		{store.PipelineIsolationRestricted, "me", errServicesUntrusted},
		{"", "other", errServicesRemote},
		{"", "me", nil},
		{"", "", nil},
	} {
		if got := e.refuseServices(store.PipelineRun{Isolation: tc.isolation}, jd, tc.node); !errors.Is(got, tc.want) {
			t.Errorf("isolation=%q node=%q: %v", tc.isolation, tc.node, got)
		}
	}
}

func TestServicesReaperRemovesOnlyKnownFinishedRuns(t *testing.T) {
	hs, fs := serviceHarness(t, func(string) execResult { return execResult{} })
	r := hs.done(hs.start(hs.save(serviceYAML), StartOptions{}).ID)
	jobs, err := hs.db.ListPipelineJobs(context.Background(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	e, ctx := hs.e, context.Background()
	for _, ids := range [][2]string{{r.ID, jobs[0].ID}, {"foreign-run", "foreign-job"}} {
		labels := e.serviceLabels(ids[0], ids[1])
		_, _ = fs.EnsureLabeledNetwork(ctx, e.serviceNetwork(ids[0], ids[1]), labels)
		svc := map[string]string{e.serviceLabel(): "db", e.runLabel(): ids[0]}
		_, _ = fs.Create(ctx, docker.ContainerSpec{Name: e.serviceContainerPrefix(ids[0], ids[1]) + "db", Labels: svc})
	}
	e.reapServices(ctx)
	if len(fs.networks) != 1 || fs.liveContainers() != 1 || fs.networks[e.serviceNetwork("foreign-run", "foreign-job")] == nil {
		t.Errorf("networks=%v containers=%d", fs.networks, fs.liveContainers())
	}
}

func TestServicesValidate(t *testing.T) {
	if _, issues := Validate([]byte(serviceYAML)); len(issues) > 0 {
		t.Fatalf("valid file refused: %v", issues)
	}
	if _, issues := Validate([]byte(strings.Replace(serviceYAML, "    checkout: false\n", "    checkout: false\n    runs_on: gpu\n", 1))); len(issues) > 0 {
		t.Errorf("services with runs_on refused: %v", issues)
	}
	for _, tc := range []struct{ name, old, new string }{
		{"bad name", "name: postgres", "name: Post_gres"},
		{"reserved", "name: postgres", "name: localhost"},
		{"image expression", "image: postgres:17", "image: \"postgres:${{ sha }}\""},
		{"privileged", "        image: postgres:17\n", "        image: postgres:17\n        privileged: true\n"},
		{"volumes", "        image: postgres:17\n", "        image: postgres:17\n        volumes: [\"/var/run/docker.sock:/s\"]\n"},
		{"duplicate", "    steps:\n", "      - { name: postgres, image: x }\n    steps:\n"},
	} {
		if _, issues := Validate([]byte(strings.Replace(serviceYAML, tc.old, tc.new, 1))); len(issues) == 0 {
			t.Errorf("%s: accepted", tc.name)
		}
	}
}

func TestServicesRemovedWhileParkedAtApproval(t *testing.T) {
	hs, fs := serviceHarness(t, func(string) execResult { return execResult{} })
	yaml := strings.Replace(serviceYAML, "      - run: go test ./...\n", "      - run: go build ./...\n      - uses: approval\n      - run: go test ./...\n", 1)
	id := hs.start(hs.save(serviceYAML), StartOptions{}).ID
	// Validation keeps approvals ahead of container steps, so the stored run is rewritten to park with services up.
	if _, err := hs.db.ExecContext(context.Background(), `UPDATE pipeline_runs SET definition = ? WHERE id = ?`, yaml, id); err != nil {
		t.Fatal(err)
	}
	hs.until(id, func(store.PipelineRun) bool {
		a, err := hs.db.ListPipelineApprovals(context.Background(), id)
		return err == nil && len(a) == 1
	})
	hs.e.Wait()
	fs.assertClean(t)
	approvals, err := hs.db.ListPipelineApprovals(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hs.db.DecidePipelineApproval(context.Background(), approvals[0].ID, "approved", "root", "", hs.e.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	if r := hs.done(id); r.Status != store.PipelineStatusSucceeded {
		t.Fatalf("status = %s %q\n%s", r.Status, r.Reason, hs.dump(id))
	}
	if len(fs.created) != 4 {
		t.Errorf("created %d containers, want services recreated on resume", len(fs.created))
	}
	fs.assertClean(t)
}

func TestServicesCaps(t *testing.T) {
	for _, tc := range []struct {
		name      string
		resources *Resources
		mem, cpu  int64
	}{
		{"default", nil, 1 << 30, 1e9},
		{"lowered", &Resources{Memory: "256Mi", CPU: 0.5}, 256 << 20, 5e8},
		{"raised to ceiling", &Resources{Memory: "64Gi", CPU: 64}, 4 << 30, 4e9},
		{"floor", &Resources{Memory: "1Ki", CPU: 0.001}, 64 << 20, 1e8},
	} {
		got := DefaultServiceLimits.resources(tc.resources)
		if got.MemoryBytes != tc.mem || got.NanoCPUs != tc.cpu {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	hs, fs := serviceHarness(t, func(string) execResult { return execResult{} })
	hs.done(hs.start(hs.save(serviceYAML), StartOptions{}).ID)
	if svc := fs.created[0]; svc.Resources == nil || svc.Resources.MemoryBytes != 1<<30 || svc.PidsLimit != 1024 {
		t.Errorf("service limits = %+v pids %d", svc.Resources, svc.PidsLimit)
	}
	hs.e.cfg.ServiceLimits = func(context.Context) ServiceLimits { return ServiceLimits{} }
	if r := hs.done(hs.start(hs.save(strings.Replace(serviceYAML, "version: 1\n", "version: 1\nname: capped\n", 1)), StartOptions{}).ID); r.Status != store.PipelineStatusFailed || !strings.Contains(r.Reason, "service_max_per_job") {
		t.Errorf("status = %s %q", r.Status, r.Reason)
	}
	for in, want := range map[Duration]time.Duration{0: time.Second, Duration(time.Millisecond): time.Second, Duration(3 * time.Second): 3 * time.Second} {
		if got := servicePoll(Service{Health: &ServiceHealth{Interval: in}}); got != want {
			t.Errorf("poll(%v) = %v", in, got)
		}
	}
}

func TestServicesReaperRemovesPrunedRunsOfThisInstanceOnly(t *testing.T) {
	hs, fs := serviceHarness(t, func(string) execResult { return execResult{} })
	e, ctx := hs.e, context.Background()
	e.cfg.InstanceID = "mine"
	for _, ids := range [][2]string{{"pruned-run", "pruned-job"}, {"other-run", "other-job"}} {
		labels := e.serviceLabels(ids[0], ids[1])
		if ids[0] == "other-run" {
			labels[spec.InstanceLabelKey] = "theirs"
		}
		_, _ = fs.EnsureLabeledNetwork(ctx, e.serviceNetwork(ids[0], ids[1]), labels)
		svc := map[string]string{e.serviceLabel(): "db", e.runLabel(): ids[0]}
		_, _ = fs.Create(ctx, docker.ContainerSpec{Name: e.serviceContainerPrefix(ids[0], ids[1]) + "db", Labels: svc})
	}
	e.reapServices(ctx)
	if len(fs.networks) != 1 || fs.liveContainers() != 1 || fs.networks[e.serviceNetwork("other-run", "other-job")] == nil {
		t.Errorf("networks=%v containers=%d", fs.networks, fs.liveContainers())
	}
}
