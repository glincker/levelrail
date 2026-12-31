package diagnose

import (
	"strings"
	"testing"
)

func TestExitedContainerHasOneCauseWithoutTimeoutAdvice(t *testing.T) {
	res := Diagnose(Input{
		ServiceName: "web",
		Attempt:     &AttemptInput{Status: "failed", Error: "readiness probe: container web-1 has no published tcp port to probe"},
		Conditions:  []ConditionInput{{Type: "Ready", Status: "False", Reason: "CrashLoopBackOff", Message: `"web-1" keeps exiting (3 restarts), next restart in 10s`}},
		Facts:       Facts{Port: 80},
	})
	if len(res.Causes) != 1 || res.Causes[0].Code != CauseCrashloopGeneric {
		t.Fatalf("causes = %+v, want the one exit cause", res.Causes)
	}
	if strings.Contains(res.Suggestion, "timeout") {
		t.Fatalf("suggestion = %q", res.Suggestion)
	}
}
