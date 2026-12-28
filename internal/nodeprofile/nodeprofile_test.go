package nodeprofile

import "testing"

func TestMergeSkipsMachineLabelsAndKeepsUntrustedPool(t *testing.T) {
	eighty := 80
	src := Profile{Labels: map[string]string{"team": "a", "region": "eu", "pool": "build"}, Thresholds: [3]*int{&eighty}}
	dst := Profile{Labels: map[string]string{"pool": "untrusted", "keep": "1"}}
	got, changes := Merge(src, dst, Sections())
	if got.Labels["team"] != "a" || got.Labels["keep"] != "1" || got.Labels["pool"] != "untrusted" || got.Labels["region"] != "" {
		t.Fatalf("labels = %v", got.Labels)
	}
	if len(changes) != 4 {
		t.Fatalf("changes = %+v", changes)
	}
	if dst.Labels["team"] != "" {
		t.Error("target map was modified")
	}
}
