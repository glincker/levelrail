package pipeline

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// fakeNodeServices is another server's daemon: it does not report network labels, and can go away.
type fakeNodeServices struct {
	*fakeServices
	offline atomic.Bool
	tooOld  error
}

func (f *fakeNodeServices) ServicesSupported() error { return f.tooOld }

func (f *fakeNodeServices) ListNetworksByPrefix(ctx context.Context, prefix string) ([]docker.NetworkInfo, error) {
	found, err := f.fakeServices.ListNetworksByPrefix(ctx, prefix)
	for i := range found {
		found[i].Labels = nil
	}
	return found, err
}

const nodeServiceYAML = "    checkout: false\n    node: n1\n"

func nodeServiceHarness(t *testing.T, h func(string) execResult) (*harness, *fakeNodeServices, string) {
	t.Helper()
	hs, local := serviceHarness(t, h)
	fs := &fakeNodeServices{fakeServices: &fakeServices{fakeRuntime: hs.rt, networks: map[string]map[string]string{}}}
	hs.e.cfg.InstanceID = "mine"
	down := errors.New("node not connected")
	inner := hs.e.cfg.Runtime
	hs.e.cfg.Runtime = func(id string) (Runtime, error) {
		if fs.offline.Load() {
			return nil, down
		}
		return inner(id)
	}
	hs.e.cfg.NodeServices = func(id string) (ServiceRuntime, error) {
		if id != "n1" || fs.offline.Load() {
			return nil, down
		}
		return fs, nil
	}
	hs.e.cfg.ServiceNodes = func(context.Context) []string {
		if fs.offline.Load() {
			return nil
		}
		return []string{"n1"}
	}
	t.Cleanup(func() {
		if len(local.networks) != 0 {
			t.Error("services of another server touched the control plane's daemon")
		}
	})
	return hs, fs, strings.Replace(serviceYAML, "    checkout: false\n", nodeServiceYAML, 1)
}

func TestNodeServicesRunAndTearDown(t *testing.T) {
	for name, exit := range map[string]int{"success": 0, "step failure": 1} {
		t.Run(name, func(t *testing.T) {
			hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{Exit: exit} })
			r := hs.done(hs.start(hs.save(yaml), StartOptions{}).ID)
			if (r.Status == store.PipelineStatusSucceeded) != (exit == 0) {
				t.Fatalf("status = %s %q\n%s", r.Status, r.Reason, hs.dump(r.ID))
			}
			if len(fs.created) != 2 || fs.created[0].Resources == nil || fs.created[0].PidsLimit != 1024 || fs.created[0].Labels[spec.InstanceLabelKey] != "mine" {
				t.Fatalf("created = %+v", fs.created)
			}
			if len(fs.volumes) != 1 {
				t.Errorf("services removed with volumes: %v", fs.volumes)
			}
			fs.assertClean(t)
		})
	}
}

func TestNodeServicesRefusedBeforeAnythingStarts(t *testing.T) {
	hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{} })
	fs.tooOld = errors.New("agent too old")
	r := hs.done(hs.start(hs.save(yaml), StartOptions{}).ID)
	if r.Status != store.PipelineStatusFailed || !strings.Contains(r.Reason, "agent too old") || len(fs.created) != 0 {
		t.Fatalf("status = %s %q, created %d", r.Status, r.Reason, len(fs.created))
	}
	jd := &Job{Services: []Service{{Name: "db", Image: "x"}}}
	fs.tooOld = nil
	for _, isolation := range []string{store.PipelineIsolationFork, store.PipelineIsolationRestricted} {
		if err := hs.e.refuseServices(store.PipelineRun{Isolation: isolation}, jd, "n1"); !errors.Is(err, errServicesUntrusted) {
			t.Errorf("%s run: %v", isolation, err)
		}
	}
}

// reapNodesNow runs one full sweep and waits for it, also while a job is still running.
func reapNodesNow(t *testing.T, e *Engine) {
	t.Helper()
	waitNodesReaped(t, e)
	e.reapServices(context.Background())
	waitNodesReaped(t, e)
}

func waitNodesReaped(t *testing.T, e *Engine) {
	t.Helper()
	waitUntil(t, "the sweep to end", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.reapingNodes) == 0
	})
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// hungServices never answers a list call until its context ends.
type hungServices struct {
	ServiceRuntime
	calls atomic.Int32
}

func (h *hungServices) ListByPrefix(ctx context.Context, _ string) ([]docker.ContainerState, error) {
	h.calls.Add(1)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestNodeServicesHungServerDoesNotStallTicks(t *testing.T) {
	hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{} })
	e, ctx := hs.e, context.Background()
	hung := &hungServices{}
	healthy := e.cfg.NodeServices
	e.cfg.NodeServices = func(id string) (ServiceRuntime, error) {
		if id == "hung" {
			return hung, nil
		}
		return healthy(id)
	}
	e.cfg.ServiceNodes = func(context.Context) []string { return []string{"hung", "n1"} }
	e.cfg.ServiceReapTimeout = func(context.Context) time.Duration { return time.Hour }

	labels := e.serviceLabels("aaaaaaaa1", "bbbbbbbb1")
	labels[e.serviceLabel()] = "db"
	_, _ = fs.Create(ctx, docker.ContainerSpec{Name: e.serviceContainerPrefix("aaaaaaaa1", "bbbbbbbb1") + "db", Labels: labels})

	// The first tick sweeps, so an inline sweep would hang here for the whole timeout.
	if r := hs.done(hs.start(hs.save(yaml), StartOptions{}).ID); r.Status != store.PipelineStatusSucceeded {
		t.Fatalf("status = %s %q", r.Status, r.Reason)
	}
	waitUntil(t, "the healthy server to be swept", func() bool { return fs.liveContainers() == 0 })
	waitUntil(t, "the hung server to be asked", func() bool { return hung.calls.Load() == 1 })
	e.reapServices(ctx)
	e.reapServices(ctx)
	if n := hung.calls.Load(); n != 1 {
		t.Errorf("a second sweep of the hung server started: %d calls", n)
	}
	e.Close()
	waitNodesReaped(t, e)
}

func TestNodeServicesSweepEndsAtTheTimeout(t *testing.T) {
	hs, _, _ := nodeServiceHarness(t, func(string) execResult { return execResult{} })
	hung := &hungServices{}
	hs.e.cfg.NodeServices = func(string) (ServiceRuntime, error) { return hung, nil }
	if got := hs.e.serviceReapTimeout(context.Background()); got != defaultServiceReapTimeout {
		t.Errorf("default timeout = %s", got)
	}
	hs.e.cfg.ServiceReapTimeout = func(context.Context) time.Duration { return 10 * time.Millisecond }
	reapNodesNow(t, hs.e)
	reapNodesNow(t, hs.e)
	if n := hung.calls.Load(); n != 2 {
		t.Errorf("a server was not swept again after its timeout: %d calls", n)
	}
}

func TestNodeServicesJobWaitsForItsSweep(t *testing.T) {
	hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{} })
	// Jobs are created and launched in one tick, so each id is claimed as it is made.
	newID := hs.e.cfg.NewID
	hs.e.cfg.NewID = func() string {
		id := newID()
		if !hs.e.claimReap(id) {
			t.Errorf("idle job %s could not be claimed", id)
		}
		return id
	}
	r := hs.start(hs.save(yaml), StartOptions{})
	for range 3 {
		if err := hs.e.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	hs.e.Wait()
	job := hs.jobs(r.ID)["test"]
	if job.Status != store.PipelineStatusPending || len(fs.created) != 0 {
		t.Fatalf("the job started during its sweep: %s, created %d", job.Status, len(fs.created))
	}
	hs.e.cfg.NewID = newID
	hs.e.releaseReap(job.ID)
	if got := hs.done(r.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("status = %s %q", got.Status, got.Reason)
	}
}

func TestNodeServicesRemovedAfterReconnect(t *testing.T) {
	hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{Block: true} })
	id := hs.start(hs.save(yaml), StartOptions{}).ID
	hs.until(id, func(store.PipelineRun) bool { return hs.rt.ran("go test") > 0 })
	ctx := context.Background()
	reapNodesNow(t, hs.e)
	if fs.liveContainers() != 2 {
		t.Fatalf("the sweep touched a running job: %d containers", fs.liveContainers())
	}
	fs.offline.Store(true)
	if err := hs.db.RequestPipelineRunCancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	hs.done(id)
	hs.e.Wait()
	if fs.liveContainers() != 2 || len(fs.networks) != 1 {
		t.Fatalf("setup: containers=%d networks=%v", fs.liveContainers(), fs.networks)
	}
	fs.offline.Store(false)
	reapNodesNow(t, hs.e)
	fs.assertClean(t)
}

func TestNodeServicesSweepKeepsWhatIsNotProvenOurs(t *testing.T) {
	hs, fs, yaml := nodeServiceHarness(t, func(string) execResult { return execResult{} })
	e, ctx := hs.e, context.Background()
	r := hs.done(hs.start(hs.save(yaml), StartOptions{}).ID)
	job := hs.jobs(r.ID)["test"]
	add := func(runID, jobID, instance string) {
		labels := e.serviceLabels(runID, jobID)
		labels[spec.InstanceLabelKey] = instance
		_, _ = fs.EnsureLabeledNetwork(ctx, e.serviceNetwork(runID, jobID), labels)
		svc := maps.Clone(labels)
		svc[e.serviceLabel()] = "db"
		_, _ = fs.Create(ctx, docker.ContainerSpec{Name: e.serviceContainerPrefix(runID, jobID) + "db", Labels: svc})
	}
	add("aaaaaaaa1", "bbbbbbbb1", "mine")
	add("cccccccc1", "dddddddd1", "theirs")
	// A network with no container left is removed only for a job this database knows.
	_, _ = fs.EnsureLabeledNetwork(ctx, e.serviceNetwork(r.ID, job.ID), nil)
	_, _ = fs.EnsureLabeledNetwork(ctx, e.serviceNetwork("eeeeeeee1", "ffffffff1"), nil)
	reapNodesNow(t, e)
	if len(fs.networks) != 2 || fs.networks[e.serviceNetwork("cccccccc1", "dddddddd1")] == nil || fs.liveContainers() != 1 {
		t.Errorf("networks=%v containers=%d", fs.networks, fs.liveContainers())
	}
	if _, kept := fs.networks[e.serviceNetwork("eeeeeeee1", "ffffffff1")]; !kept {
		t.Error("a network of an unknown run was removed")
	}
}
