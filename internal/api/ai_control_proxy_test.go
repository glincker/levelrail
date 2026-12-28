package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentsCannotChangeProxyIntegration(t *testing.T) {
	s := store.AIControlSettings{Mode: store.AIControlModeAdmin}
	for _, pattern := range []string{"POST /api/v1/system/proxy-integration/setup", "PUT /api/v1/settings/proxy-integration"} {
		allowed, reason, err := evaluateAgentAccess(s, true, agentRequest{Ability: AbilityRoot, Pattern: pattern}, nil)
		if err != nil || allowed || reason != msgAgentNoAccounts {
			t.Errorf("%s: allowed=%v reason=%q err=%v", pattern, allowed, reason, err)
		}
	}
}
