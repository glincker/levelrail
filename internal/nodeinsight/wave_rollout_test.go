package nodeinsight

import (
	"testing"
	"time"
)

func fleet(n int, version string) []WaveNode {
	out := make([]WaveNode, n)
	for i := range out {
		out[i] = WaveNode{ID: string(rune('a' + i)), Online: true, Version: version}
	}
	return out
}

func TestWaveCheckWithHoldsLaterWavesInOrder(t *testing.T) {
	nodes := fleet(6, "1.0.0")
	o := WaveOptions{Size: 2, Waves: 3}
	if d := WaveCheckWith("c", o, nodes, "1.1.0"); d.Wait == "" {
		t.Fatal("wave 2 must wait for wave 1")
	}
	nodes[0].Version, nodes[1].Version = "1.1.0", "1.1.0"
	if d := WaveCheckWith("c", o, nodes, "1.1.0"); d.Wait != "" {
		t.Fatalf("wave 2 should start, got %q", d.Wait)
	}
	if d := WaveCheckWith("e", o, nodes, "1.1.0"); d.Wait == "" {
		t.Fatal("wave 3 must wait for wave 2")
	}
	nodes[2].Version, nodes[3].Version = "1.1.0", "1.1.0"
	if d := WaveCheckWith("f", o, nodes, "1.1.0"); d.Wait != "" {
		t.Fatalf("wave 3 should start, got %q", d.Wait)
	}
}

func TestWaveCheckWithSoakGate(t *testing.T) {
	now := time.Now()
	nodes := fleet(3, "1.1.0")
	nodes[0].Since = now.Add(-time.Minute)
	o := WaveOptions{Size: 1, Soak: 5 * time.Minute, Now: now}
	if d := WaveCheckWith("b", o, nodes, "1.1.0"); d.Wait == "" {
		t.Fatal("must wait inside the health window")
	}
	o.Now = now.Add(10 * time.Minute)
	if d := WaveCheckWith("b", o, nodes, "1.1.0"); d.Wait != "" {
		t.Fatalf("window passed, got %q", d.Wait)
	}
}

func TestRolloutPauseResumeAbort(t *testing.T) {
	now := time.Now()
	nodes := fleet(3, "1.0.0")
	nodes[0].RolledBackFrom = "1.1.0"
	o := WaveOptions{Size: 1}
	d := WaveCheckWith("b", o, nodes, "1.1.0")
	if !d.Halted || d.Paused || d.FailedNode != "a" {
		t.Fatalf("rollback must halt, got %+v", d)
	}
	var c RolloutControl
	c, ok := c.Transition("pause", "1.1.0", "system", now)
	if !ok {
		t.Fatal("pause refused")
	}
	o.Control = c
	if d := WaveCheckWith("a", o, nodes, "1.1.0"); !d.Paused {
		t.Fatalf("pause must hold even wave 1, got %+v", d)
	}
	if _, ok := c.Transition("pause", "1.1.0", "x", now); ok {
		t.Fatal("double pause must be refused")
	}
	c, ok = c.Transition("resume", "1.1.0", "ann", now)
	if !ok || c.State != RolloutResumed {
		t.Fatalf("resume failed: %+v", c)
	}
	o.Control = c
	nodes[0].Version = "1.0.0"
	nodes[1].Version = "1.1.0"
	if d := WaveCheckWith("c", o, nodes, "1.1.0"); d.Wait != "" && d.Halted {
		t.Fatalf("resume must not re-halt on the failed node, got %+v", d)
	}
	if _, ok := c.Transition("resume", "1.1.0", "ann", now); ok {
		t.Fatal("resume of a running rollout must be refused")
	}
	c, _ = c.Transition("abort", "1.1.0", "ann", now)
	o.Control = c
	if d := WaveCheckWith("a", o, nodes, "1.1.0"); !d.Paused {
		t.Fatal("abort must stop everything")
	}
	if d := WaveCheckWith("a", o, nodes, "1.2.0"); d.Paused {
		t.Fatal("a new target starts clean")
	}
}

func TestEffectiveWaveSizeAndStatus(t *testing.T) {
	if got := EffectiveWaveSize(1, 25, 10); got != 3 {
		t.Fatalf("want 3, got %d", got)
	}
	if got := EffectiveWaveSize(0, 0, 10); got != 0 {
		t.Fatalf("want 0, got %d", got)
	}
	nodes := fleet(4, "1.0.0")
	nodes[0].Version = "1.1.0"
	r := BuildRollout(WaveOptions{Size: 1, Waves: 3}, nodes, "1.1.0")
	if r.State != RolloutStaged || r.OnTarget != 1 || r.CurrentWave != 2 || r.Total != 4 {
		t.Fatalf("unexpected status %+v", r)
	}
	if r := BuildRollout(WaveOptions{}, nodes, "1.1.0"); r.State != "" {
		t.Fatalf("staging off must report no state, got %+v", r)
	}
}
