package diagnose

import "testing"

func TestForcedStopIsNotBlamedOnMemory(t *testing.T) {
	causes := Analyze(Input{ServiceName: "web", Facts: Facts{HasExit: true, ExitCode: 137, ForcedStop: true, MemoryBytes: 1 << 29}})
	if len(causes) != 1 || causes[0].Code != CauseForcedStop {
		t.Fatalf("causes = %+v, want only %s", causes, CauseForcedStop)
	}
}
