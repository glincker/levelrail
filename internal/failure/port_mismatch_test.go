package failure

import "testing"

func TestPortMismatchVerdictIsAPortFailure(t *testing.T) {
	got, ok := Classify(Input{Status: "failed", Error: "readiness probe: the app listens on port 8080 but the configured port is 3000: change the app port to 8080 and redeploy"}, Options{})
	if !ok || got.Code != CodePortNotListening {
		t.Fatalf("code = %q (failing %v), want %q", got.Code, ok, CodePortNotListening)
	}
}
