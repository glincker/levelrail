package docker

import "testing"

func TestRuncComponent(t *testing.T) {
	cases := []struct {
		comp, version, want, other string
	}{
		{"runc", "1.2.3", "1.2.3", ""},
		{"OCI Runtime (runc)", "runc version 1.1.11\ncommit: abc", "1.1.11", ""},
		{"OCI Runtime (crun)", "crun version 1.14", "", "crun"},
	}
	for _, c := range cases {
		ver, found, other := RuncComponent([]EngineComponent{{Name: c.comp, Version: c.version}})
		if ver != c.want || found != (c.want != "") || other != c.other {
			t.Errorf("%s: %q %v %q", c.comp, ver, found, other)
		}
	}
}
