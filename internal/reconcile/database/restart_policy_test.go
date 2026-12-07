package database

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type syncRuntime struct {
	*fakeRuntime
	synced  []string
	current string
}

func (s *syncRuntime) SyncRestartPolicy(_ context.Context, _, want string) (bool, error) {
	if s.current == want {
		return false, nil
	}
	s.current = want
	s.synced = append(s.synced, want)
	return true, nil
}

func policyOf(v string) func(context.Context) string {
	return func(context.Context) string { return v }
}

func TestNewDatabaseGetsUnlessStopped(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithRestartPolicy(policyOf("unless-stopped")))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rt.lastCreateSpec.RestartPolicy; got != "unless-stopped" {
		t.Fatalf("restart policy = %q, want unless-stopped", got)
	}
}

func TestRestartPolicyOffKeepsDockerDefault(t *testing.T) {
	rt := newFakeRuntime()
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithRestartPolicy(policyOf("no")))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rt.lastCreateSpec.RestartPolicy; got != "" {
		t.Fatalf("restart policy = %q, want empty", got)
	}
}

func TestExistingRunningDatabaseIsFixedInPlace(t *testing.T) {
	fake := newFakeRuntime()
	fake.seed(containerName("main"), "redis:7", true)
	rt := &syncRuntime{fakeRuntime: fake, current: "no"}
	desired := &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}
	c := New("main", &fakeStore{db: desired}, rt, WithRestartPolicy(policyOf("unless-stopped")))
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cond := conditionOf(t, res); cond.Reason != "AlreadyRunning" {
		t.Fatalf("reason = %q, want AlreadyRunning", cond.Reason)
	}
	if len(rt.synced) != 1 || rt.synced[0] != "unless-stopped" {
		t.Fatalf("synced = %v", rt.synced)
	}
	if fake.createCalls != 0 || fake.stopCalls != 0 || fake.removeCalls != 0 {
		t.Fatalf("database was restarted or recreated: create=%d stop=%d remove=%d", fake.createCalls, fake.stopCalls, fake.removeCalls)
	}
	// A second pass finds nothing to change.
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.synced) != 1 {
		t.Fatalf("second pass changed the policy again: %v", rt.synced)
	}
}

func TestRemoteNodeRestartPolicyWarnsOncePerNode(t *testing.T) {
	if !warnRemoteRestartPolicyOnce("node-remote-a") {
		t.Fatal("first pass on a remote node must warn")
	}
	if warnRemoteRestartPolicyOnce("node-remote-a") {
		t.Fatal("a second pass on the same node warned again")
	}
	if !warnRemoteRestartPolicyOnce("node-remote-b") {
		t.Fatal("another node must get its own warning")
	}
}
