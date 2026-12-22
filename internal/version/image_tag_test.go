package version

import "testing"

func TestImageTag(t *testing.T) {
	for in, want := range map[string]string{
		"": "edge", "dev": "edge", "v1.7.0": "1.7.0", "v1.7.0-rc.1": "1.7.0-rc.1", "1.7.0": "1.7.0",
		"1.7.6-dev.b109e9e82": "edge", "v1.7.6-dev.b109e9e82": "edge", "1.7.6-beta.1": "1.7.6-beta.1",
		"v2.0.0-b0f247d49f": "edge", "v1.8.1-308-gb0f247d49f": "edge", "v2.0.0-b0f247d49f-dirty": "edge",
	} {
		if got := ImageTag(in); got != want {
			t.Errorf("ImageTag(%q) = %q, want %q", in, got, want)
		}
	}
}
