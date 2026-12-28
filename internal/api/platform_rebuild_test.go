package api

import "testing"

func TestDecidePlatformFix(t *testing.T) {
	for _, tc := range []struct {
		name          string
		source        bool
		arch, blocked string
		want          bool
	}{
		{"source app", true, "arm64", "", true},
		{"prebuilt image", false, "arm64", "", false},
		{"unknown arch", true, "", "", false},
		{"blocked", true, "arm64", "no registry", false},
	} {
		got, reason := decidePlatformFix(tc.source, tc.arch, tc.blocked)
		if got != tc.want || (!got && reason == "") {
			t.Errorf("%s: got %v %q", tc.name, got, reason)
		}
	}
}
