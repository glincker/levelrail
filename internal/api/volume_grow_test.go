package api

import "testing"

func TestDecideVolumeGrow(t *testing.T) {
	cases := []struct {
		name               string
		used, target, free int64
		want               bool
		growth             int64
	}{
		{"enough space", 10, 30, 50, true, 20},
		{"not enough space", 10, 100, 50, false, 90},
		{"smaller than used", 40, 30, 500, false, 0},
		{"free unknown", 10, 30, -1, false, 20},
		{"used unknown fits", -1, 30, 50, true, 30},
	}
	for _, c := range cases {
		g, ok, reason := decideVolumeGrow(c.used, c.target, c.free)
		if ok != c.want || g != c.growth || (!ok && reason == "") {
			t.Errorf("%s: got growth=%d ok=%v reason=%q", c.name, g, ok, reason)
		}
	}
	if n, err := parseVolumeSize("20G"); err != nil || n != 20<<30 {
		t.Errorf("parse 20G = %d, %v", n, err)
	}
	if _, err := parseVolumeSize("x"); err == nil {
		t.Error("expected error for x")
	}
}
