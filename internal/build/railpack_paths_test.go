package build

import "testing"

// These are paths in a Linux image: a Windows host must not turn them into "\\app\\dist".
func TestDeployLayerPathsUseSlashes(t *testing.T) {
	for _, c := range []struct {
		include   string
		local     bool
		src, dest string
	}{
		{"dist", false, "/app/dist", "/app/dist"},
		{"/root/.cache", false, "/root/.cache", "/root/.cache"},
		{".", false, "/app", "/app"},
		{"web/dist", true, "web/dist", "/app/dist"},
	} {
		if src, dest := deployLayerPaths(c.include, c.local); src != c.src || dest != c.dest {
			t.Errorf("deployLayerPaths(%q, %v) = %q, %q; want %q, %q", c.include, c.local, src, dest, c.src, c.dest)
		}
	}
}
