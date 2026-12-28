package api

import "testing"

func TestAgentsCannotLiftBuildQueuePause(t *testing.T) {
	for _, pattern := range []string{"POST /api/v1/builds/queue/resume", "POST /api/v1/builds/queue/drain"} {
		if agentRefusedRoutes[pattern] != msgAgentNoLift {
			t.Errorf("an agent may call %s", pattern)
		}
	}
}
