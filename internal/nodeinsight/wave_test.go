package nodeinsight

import "testing"

func TestWaveCheckFirstNodeFailsHaltsTheRest(t *testing.T) {
	nodes := []WaveNode{
		{ID: "n1", Online: true, Version: "1.0.0", RolledBackFrom: "1.1.0"},
		{ID: "n2", Online: true, Version: "1.0.0"},
		{ID: "n3", Online: true, Version: "1.0.0"},
	}
	if d := WaveCheck("n1", 1, nodes, "1.1.0"); d.Wait != "" {
		t.Errorf("the wave node itself must be attempted, got %q", d.Wait)
	}
	for _, id := range []string{"n2", "n3"} {
		d := WaveCheck(id, 1, nodes, "1.1.0")
		if d.Wait == "" || !d.Halted || d.FailedNode != "n1" {
			t.Errorf("%s: want halted by n1, got %+v", id, d)
		}
	}
}

func TestWaveCheckWaitsThenReleases(t *testing.T) {
	nodes := []WaveNode{{ID: "n1", Online: true, Version: "1.0.0"}, {ID: "n2", Online: true, Version: "1.0.0"}}
	if d := WaveCheck("n2", 1, nodes, "1.1.0"); d.Wait == "" || d.Halted {
		t.Errorf("want a plain wait while n1 is behind, got %+v", d)
	}
	nodes[0].Version = "1.1.0"
	if d := WaveCheck("n2", 1, nodes, "1.1.0"); d.Wait != "" {
		t.Errorf("want release once n1 runs the target, got %+v", d)
	}
	nodes[0].Online = false
	if WaveCheck("n2", 1, nodes, "1.1.0").Wait == "" {
		t.Error("an offline wave node must hold the rest")
	}
}

func TestWaveCheckOffByDefault(t *testing.T) {
	nodes := []WaveNode{{ID: "n1", Version: "1.0.0"}, {ID: "n2", Version: "1.0.0"}}
	if d := WaveCheck("n2", 0, nodes, "1.1.0"); d.Wait != "" {
		t.Errorf("size 0 must not stage, got %+v", d)
	}
}
