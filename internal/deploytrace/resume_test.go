package deploytrace

import (
	"strings"
	"testing"
	"time"
)

func TestResumeStepSaysAStoppedDeployMayBePartlyApplied(t *testing.T) {
	s := ResumeStep("dep_1", false, time.Now())
	if s.Reason != ResumeStopped || !strings.Contains(s.Detail, "may already be applied") || strings.Contains(s.Detail, "before") {
		t.Fatalf("step = %+v, want a warning that part of it may be applied", s)
	}
}
