package database

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fencedStore struct {
	fakeStore
	fence *store.DatabaseFence
	err   error
}

func (s *fencedStore) GetDatabaseFence(context.Context, string) (*store.DatabaseFence, error) {
	return s.fence, s.err
}

func fencedDB(fenced bool) *store.DesiredDatabase {
	return &store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7", HasWriterFence: fenced}
}

type oldAgentRuntime struct{ *fakeRuntime }

func (oldAgentRuntime) CanFenceStart() bool { return false }

func TestFence_AgentWithoutFenceSupport(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fenced  bool
		running bool
	}{{"no copies running", false, true}, {"no copies stopped", false, false}, {"fenced writer running", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			// The unreadable fence must not matter for a database that never had copies.
			s := &fencedStore{fakeStore: fakeStore{db: fencedDB(tc.fenced)}, err: errors.New("db locked")}
			if tc.fenced {
				s.fence, s.err = writerFence(1, 1, ""), nil
			}
			rt := newFakeRuntime()
			// A fenced writer on an old image would be replaced if the gate let it through.
			image := ImageRef(store.EngineRedis, "7")
			if tc.fenced {
				image = ImageRef(store.EngineRedis, "6")
			}
			rt.seed(containerName("cache"), image, tc.running)
			rt.volumes[dataVolumeName("cache")] = true

			res, _ := New("cache", s, oldAgentRuntime{rt}).Reconcile(context.Background())

			if rt.stopCalls != 0 || rt.createCalls != 0 || rt.removeCalls != 0 {
				t.Errorf("stop/create/remove = %d/%d/%d: %+v", rt.stopCalls, rt.createCalls, rt.removeCalls, res.Conditions)
			}
			if !rt.containers[containerName("cache")].Running {
				t.Errorf("not running: %+v", res.Conditions)
			}
		})
	}
}

func TestFence_OldAgentStaleWriterIsStopped(t *testing.T) {
	s := &fencedStore{fakeStore: fakeStore{db: fencedDB(true)}, fence: writerFence(2, 2, "")}
	rt := newFakeRuntime()
	rt.seed(containerName("cache"), ImageRef(store.EngineRedis, "7"), true)
	rt.volumes[dataVolumeName("cache")] = true

	res, _ := New("cache", s, oldAgentRuntime{rt}).Reconcile(context.Background())

	if rt.containers[containerName("cache")].Running || rt.createCalls != 0 || rt.removeCalls != 0 {
		t.Errorf("stale writer not just stopped: %+v", res.Conditions)
	}
	if res.Conditions[0].Reason != reasonFencedStale {
		t.Errorf("reason = %q, want %q", res.Conditions[0].Reason, reasonFencedStale)
	}
}

func writerFence(epoch, primaryEpoch uint64, node string) *store.DatabaseFence {
	return &store.DatabaseFence{Epoch: epoch, Incarnation: "abc", Replicas: 1, HasPrimary: true, PrimaryNodeID: node, PrimaryEpoch: primaryEpoch}
}

func TestFenceGate_StartDecisions(t *testing.T) {
	image := ImageRef(store.EngineRedis, "7")
	for _, tc := range []struct {
		name          string
		fence         *store.DatabaseFence
		fenceErr      error
		labels        map[string]string
		labelsUnknown bool
		running       bool
		wantStarted   bool
		wantStops     int
		wantReason    string
	}{
		{name: "no copies starts as before", wantStarted: true},
		{name: "current writer starts", fence: writerFence(1, 1, ""), wantStarted: true},
		{name: "lookup error never starts", fenceErr: errors.New("db locked"), wantReason: reasonFenceUnknown},
		{name: "unreadable labels never start", fence: writerFence(1, 1, ""), labelsUnknown: true, wantReason: reasonFenceUnknown},
		{name: "unlabeled container is old after a bump", fence: writerFence(2, 2, ""), wantReason: reasonFencedStale},
		{name: "older label never starts", fence: writerFence(3, 3, ""), labels: map[string]string{fenceEpochLabelKey: "2"}, wantReason: reasonFencedStale},
		{name: "older running writer is stopped", fence: writerFence(2, 2, ""), running: true, wantStops: 1, wantReason: reasonFencedStale},
		{name: "running newer epoch is stopped", fence: writerFence(1, 1, ""), labels: map[string]string{fenceEpochLabelKey: "2"}, running: true, wantStops: 1, wantReason: reasonFencedStale},
		{name: "running non writer is stopped", fence: writerFence(1, 1, "node-b"), labelsUnknown: true, running: true, wantStops: 1, wantReason: reasonFencedNotWriter},
		{name: "label ahead of the store never starts", fence: writerFence(1, 1, ""), labels: map[string]string{fenceEpochLabelKey: "2"}, wantReason: reasonFencedStale},
		{name: "old writer after a promotion is stopped", fence: writerFence(2, 2, "node-b"), labels: map[string]string{fenceEpochLabelKey: "1"}, running: true, wantStops: 1, wantReason: reasonFencedNotWriter},
		{name: "writer is another node", fence: writerFence(1, 1, "node-b"), wantReason: reasonFencedNotWriter},
		{name: "copies without a fence record", fence: &store.DatabaseFence{Replicas: 1}, labels: map[string]string{fenceEpochLabelKey: "0"}, wantReason: reasonFencedNotWriter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fencedStore{fakeStore: fakeStore{db: fencedDB(tc.fence != nil || tc.fenceErr != nil)}, fence: tc.fence, err: tc.fenceErr}
			rt := newFakeRuntime()
			rt.seed(containerName("cache"), image, tc.running)
			rt.volumes[dataVolumeName("cache")] = true
			rt.containers[containerName("cache")].Labels = tc.labels
			rt.containers[containerName("cache")].LabelsUnknown = tc.labelsUnknown

			res, _ := New("cache", s, rt).Reconcile(context.Background())

			got := rt.containers[containerName("cache")]
			if tc.wantReason == "" {
				if !got.Running {
					t.Fatalf("not started: %+v", res.Conditions)
				}
				return
			}
			if got.Running || tc.wantStarted {
				t.Errorf("fenced container is running")
			}
			if res.Conditions[0].Reason != tc.wantReason {
				t.Errorf("reason = %q, want %q", res.Conditions[0].Reason, tc.wantReason)
			}
			if rt.stopCalls != tc.wantStops || rt.createCalls != 0 || rt.removeCalls != 0 {
				t.Errorf("stop/create/remove = %d/%d/%d", rt.stopCalls, rt.createCalls, rt.removeCalls)
			}
		})
	}
}

// A create that succeeded before a failed start must not be started once the epoch moved on.
func TestFence_HalfSucceededCreateIsNotStartedAfterBump(t *testing.T) {
	s := &fencedStore{fakeStore: fakeStore{db: fencedDB(true)}, fence: writerFence(1, 1, "")}
	rt := newFakeRuntime()
	rt.startErr = errors.New("boom")
	c := New("cache", s, rt)
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("want the start failure")
	}
	if got := rt.lastCreateSpec.Labels[fenceEpochLabelKey]; got != "1" || rt.lastCreateSpec.RestartPolicy != "" {
		t.Fatalf("label %q, restart policy %q", got, rt.lastCreateSpec.RestartPolicy)
	}
	state := rt.containers[containerName("cache")]
	state.Labels = map[string]string{fenceEpochLabelKey: "1"}
	rt.startErr = nil
	s.fence = writerFence(2, 1, "")

	res, _ := c.Reconcile(context.Background())

	if state.Running || res.Conditions[0].Reason != reasonFencedNotWriter {
		t.Fatalf("running=%v conditions=%+v", state.Running, res.Conditions)
	}
}

func (s *fencedStore) LockDatabaseFence(string) func() { return func() {} }

func TestLockContainerStart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		node    string
		labels  map[string]string
		oldNode bool
		wantErr bool
	}{
		{name: "writer"},
		{name: "not the writer", node: "node-b", wantErr: true},
		{name: "old epoch container", labels: map[string]string{fenceEpochLabelKey: "9"}, wantErr: true},
		{name: "agent cannot fence", oldNode: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fencedStore{fakeStore: fakeStore{db: fencedDB(true)}, fence: writerFence(1, 1, tc.node)}
			fake := newFakeRuntime()
			fake.seed(containerName("cache"), "redis", true)
			fake.containers[containerName("cache")].Labels = tc.labels
			var rt docker.Runtime = fake
			if tc.oldNode {
				rt = oldAgentRuntime{fake}
			}
			ctx, unlock, err := LockContainerStart(context.Background(), s, rt, containerName("cache"))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				return
			}
			defer unlock()
			if _, token, ok := docker.StartFenceFrom(ctx); !ok || token != 1 {
				t.Errorf("start fence = %d, %v", token, ok)
			}
		})
	}
}

func TestContainerEpoch(t *testing.T) {
	for _, tc := range []struct {
		labels map[string]string
		want   uint64
	}{{nil, 1}, {map[string]string{fenceEpochLabelKey: "4"}, 4}, {map[string]string{fenceEpochLabelKey: "x"}, 0}} {
		if got := containerEpoch((&docker.ContainerState{Labels: tc.labels}).Labels); got != tc.want {
			t.Errorf("containerEpoch(%v) = %d, want %d", tc.labels, got, tc.want)
		}
	}
}
