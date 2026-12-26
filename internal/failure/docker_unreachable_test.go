package failure

import "testing"

func TestClassifyDockerUnreachableForms(t *testing.T) {
	for _, msg := range []string{
		"docker guard: upstream docker daemon unreachable",
		"docker: list containers: dial tcp 10.0.0.2:2375: connect: connection refused",
		"docker: daemon is not responding",
	} {
		got, ok := Classify(Input{Status: "failed", Error: msg}, Options{})
		if !ok || got.Code != CodeDockerUnreachable {
			t.Errorf("%q: code = %q, want %q", msg, got.Code, CodeDockerUnreachable)
		}
	}
}
