package version

import "testing"

func TestImageTag(t *testing.T) {
	for in, want := range map[string]string{
		"": "edge", "dev": "edge", "v1.7.0": "1.7.0", "v1.7.0-rc.1": "1.7.0-rc.1", "1.7.0": "1.7.0",
	} {
		if got := ImageTag(in); got != want {
			t.Errorf("ImageTag(%q) = %q, want %q", in, got, want)
		}
	}
}
