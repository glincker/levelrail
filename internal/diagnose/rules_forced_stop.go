package diagnose

// CauseForcedStop is a stop that was asked for and ended with a kill.
const CauseForcedStop = "FORCED_STOP"

func ruleForcedStop(in Input, _ []line) *Cause {
	// ref: a49ea56055bb
	f := in.Facts
	if f.BuildFailed || f.OOMKilled || !f.ForcedStop {
		return nil
	}
	return &Cause{
		Code:        CauseForcedStop,
		Title:       "Killed because it did not stop when asked",
		Explanation: "The container was asked to stop, did not exit in time and was killed. This is not a memory problem.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{{Source: "container_state", Excerpt: "exit code 137 after a stop request"}},
		Fixes:       []Fix{{Label: "Run Fix and check for clean stops", Kind: FixManual, Hint: "See why and fix it with: apps stops fix " + in.ServiceName}},
	}
}
