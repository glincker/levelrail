package api

import "testing"

const fdLimitsFixture = `Limit                     Soft Limit           Hard Limit           Units
Max cpu time              unlimited            unlimited            seconds
Max open files            1024                 524288               files
Max locked memory         8388608              8388608              bytes
`

func TestFDHeadroomParseAndVerdict(t *testing.T) {
	n, ok := parseMaxOpenFiles(fdLimitsFixture)
	if !ok || n != 1024 {
		t.Fatalf("parse = %d %v, want 1024 true", n, ok)
	}
	if n, ok := parseMaxOpenFiles("Max open files unlimited unlimited files\n"); !ok || n != -1 {
		t.Errorf("unlimited = %d %v", n, ok)
	}
	if _, ok := parseMaxOpenFiles("nothing here"); ok {
		t.Error("missing line must not parse")
	}
	cases := []struct {
		name string
		in   fdInputs
		want string
	}{
		{"ok", fdInputs{open: 100, limit: 1024, warnPct: 70}, doctorStatusOK},
		{"over share", fdInputs{open: 800, limit: 1024, warnPct: 70}, doctorStatusWarn},
		{"docker low", fdInputs{open: 10, limit: 1024, warnPct: 70, dockerLimit: 1024, containers: 100}, doctorStatusWarn},
		{"docker fine", fdInputs{open: 10, limit: 1024, warnPct: 70, dockerLimit: 1048576, containers: 100}, doctorStatusOK},
		{"unlimited", fdInputs{open: 10, limit: -1, warnPct: 70}, doctorStatusOK},
	}
	for _, c := range cases {
		if got := fdVerdict(c.in); got.Status != c.want {
			t.Errorf("%s: status = %s, want %s", c.name, got.Status, c.want)
		}
	}
}
