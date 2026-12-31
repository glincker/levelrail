package stuck

import (
	"strings"
	"testing"
)

func TestExplainExitedAppHasNoHealthCheckCause(t *testing.T) {
	rep := Explain(Input{
		Kind: "app", Name: "web",
		Conditions: []Condition{{Type: "Ready", Status: "False", Reason: "CrashLoopBackOff", Message: "web keeps exiting"}},
		Ctx:        Context{LastError: "readiness probe: container exited"},
	})
	if len(rep.Causes) != 1 || rep.Causes[0].Code != CauseCrashloop {
		t.Fatalf("causes = %+v, want only the crash loop", rep.Causes)
	}
	for _, e := range rep.Causes[0].Evidence {
		if strings.Contains(e, "reason CrashLoopBackOff") {
			t.Fatalf("evidence shows internals: %q", e)
		}
	}
}
