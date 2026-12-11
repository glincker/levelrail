package diagnose

import "testing"

func TestCreateFailedNamesThePullProblem(t *testing.T) {
	cases := map[string]string{
		`create "a": docker: pull image "nginx:nope": not found`:     "ImageNotFound",
		`create "a": docker: pull image "r/x": unauthorized`:         "RegistryAuthDenied",
		`create "a": docker: pull image "r/x": no matching manifest`: "PlatformMismatch",
		`create "a": docker: pull image "r/x": connection reset`:     "ImagePullFailed",
		`create "a": bind: address not found`:                        "CreateFailed",
	}
	for message, want := range cases {
		if got := RefineReason("CreateFailed", message); got != want {
			t.Errorf("RefineReason(%q) = %q, want %q", message, got, want)
		}
	}
}
