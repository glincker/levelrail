package telemetry

import "testing"

func TestMaskPathIDs(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/v1/users/{userId}/orders/a/b/c":      "/v1/users/{userId}/orders/a/b/c",
		"/hook/9f86d081884c7d659a2feaa0/run":   "/hook/:id/run",
		"/assets/9f86d081884c7d659a2feaa0.js":  "/assets/:id.js",
		"/assets/app.js":                       "/assets/app.js",
		"/files/{name}.json":                   "/files/{name}.json",
		"/service-worker-registration-helpers": "/service-worker-registration-helpers",
		"/":                                    "/",
	} {
		if got := MaskPathIDs(in); got != want {
			t.Errorf("MaskPathIDs(%q) = %q, want %q", in, got, want)
		}
	}
}
