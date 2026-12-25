package catalog

import "testing"

func TestAddedIn(t *testing.T) {
	recorded := map[string]string{"old": "1.8.0", "current": "2.0.2"}
	manifest := &Manifest{}
	for _, tc := range []struct {
		name, id, running, release string
		manifest                   *Manifest
		isNew                      bool
	}{
		{"earlier release", "old", "v2.0.2", "1.8.0", manifest, false},
		{"this release", "current", "v2.0.2", "2.0.2", manifest, true},
		{"release candidate", "current", "v2.0.2-rc.1", "2.0.2", manifest, true},
		{"not released before", "fresh", "v2.0.3", "2.0.3", manifest, true},
		{"development build", "fresh", "dev", "", manifest, true},
		{"development build, old entry", "old", "dev", "1.8.0", manifest, false},
		{"no manifest", "legacy", "v2.0.2", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release, isNew := addedIn(recorded, Template{ID: tc.id, Manifest: tc.manifest}, tc.running)
			if release != tc.release || isNew != tc.isNew {
				t.Fatalf("got %q, %v; want %q, %v", release, isNew, tc.release, tc.isNew)
			}
		})
	}
}
