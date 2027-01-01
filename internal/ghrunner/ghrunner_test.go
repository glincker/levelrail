package ghrunner

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSatisfiable(t *testing.T) {
	for _, tc := range []struct {
		labels []string
		want   bool
	}{
		{[]string{"self-hosted", "linux", "x64", "CI-Runner"}, true},
		{[]string{"ci-runner"}, true},
		{[]string{"self-hosted"}, false},
		{[]string{"ci-runner", "arm64"}, false},
		{[]string{"ci-runner", "gpu"}, false},
	} {
		if got := Satisfiable(tc.labels, "ci-runner", "amd64"); got != tc.want {
			t.Errorf("%v: got %v", tc.labels, got)
		}
	}
}

func TestSpecGrantsNothing(t *testing.T) {
	s := Spec("n", "holder", "cfg", Limits{Image: "i", CPUs: 2, MemoryMB: 1024, PIDs: 100, Timeout: time.Minute})
	if len(s.Volumes) != 0 || len(s.BindMounts) != 0 || len(s.CapAdd) != 0 {
		t.Fatalf("spec grants access: %+v", s)
	}
	if s.PidsLimit == 0 || s.Resources == nil || s.Resources.SwapMemoryBytes != s.Resources.MemoryBytes || s.Command[2] != "60" {
		t.Fatalf("spec is unbounded: %+v", s)
	}
}

func TestEgressHolderBlocksNodeAndPrivateNetworks(t *testing.T) {
	s := Spec("n", "holder", "cfg", Limits{Timeout: time.Minute})
	if s.NetworkMode != "container:holder" || s.Network != nil {
		t.Fatalf("runner is not inside the holder's network: %+v", s)
	}
	h := EgressHolder("h", "job-net", []string{"203.0.113.7:9000", "2001:db8::1", ""}, time.Minute)
	if h.Env["CI_BLOCK"] != "203.0.113.7" || h.Network.Name != "job-net" {
		t.Fatalf("holder: %+v", h)
	}
	for _, want := range []string{"set -e", "169.254.0.0/16", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "$CI_BLOCK", "ip6tables -P OUTPUT DROP", "touch " + EgressReadyMarker} {
		if !strings.Contains(h.Command[0], want) {
			t.Errorf("script lacks %q", want)
		}
	}
}

func TestPoolBoundsAndSwap(t *testing.T) {
	var p Pool
	one := func() int { return 1 }
	started := make(chan int64, 4)
	release := make(chan struct{})
	run := func(id int64) func(context.Context) {
		return func(ctx context.Context) {
			started <- id
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	}
	next := func() int64 {
		select {
		case id := <-started:
			return id
		case <-time.After(5 * time.Second):
			t.Fatal("nothing started")
			return 0
		}
	}
	p.Submit(1, one, run(1))
	p.Submit(2, one, run(2))
	if got := p.Submit(2, one, run(2)); got != Duplicate {
		t.Fatalf("second submit: %s", got)
	}
	if got := next(); got != 1 || len(started) != 0 {
		t.Fatalf("started %d with %d extra", got, len(started))
	}
	// The runner for job 1 took job 2, so job 1 still needs a runner.
	p.Started(1, 2)
	p.Completed(2, false)
	release <- struct{}{}
	if got := next(); got != 1 {
		t.Fatalf("requeued job: %d", got)
	}
	// A job cancelled before any runner took it stops its idle runner.
	p.Submit(3, one, run(3))
	p.Completed(1, true)
	if got := next(); got != 3 {
		t.Fatalf("after cancel: %d", got)
	}
	close(release)
}

func TestRunnerNameRoundTrip(t *testing.T) {
	if id, ok := LaunchedFor(RunnerName(42, "ab")); !ok || id != 42 {
		t.Fatalf("got %d %v", id, ok)
	}
	if _, ok := LaunchedFor("someone-elses"); ok {
		t.Fatal("foreign name matched")
	}
}
