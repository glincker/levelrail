package diagnose

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/deploysafety"
)

func TestExitReasonsMatchDeploySafety(t *testing.T) {
	want := []string{deploysafety.ReasonCrashLoopBackOff, deploysafety.ReasonExitedDuringReadiness, deploysafety.ReasonExitedDuringWindow}
	if !slices.Equal(exitReasons, want) {
		t.Fatalf("exitReasons = %v, want %v", exitReasons, want)
	}
}
