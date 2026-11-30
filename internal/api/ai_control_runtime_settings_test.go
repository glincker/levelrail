package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestAIControlGate_RuntimeSafetySettings(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	fence := "/api/v1/settings/runtime/" + runtimesettings.KeyAgentFenceRequired
	scaleIn := "/api/v1/settings/runtime/" + runtimesettings.KeyNodesScaleIn
	aiKey := "/api/v1/settings/runtime/ai_control.mode"
	tests := []struct {
		name, token, method, target, body string
		blocked                           bool
	}{
		{"agent cannot set fence key", "agent-root", "PUT", fence, `{"value":true}`, true},
		{"agent cannot reset fence key", "agent-root", "DELETE", fence, "", true},
		{"agent cannot set nodes key", "agent-root", "PUT", scaleIn, `{"value":true}`, true},
		{"agent cannot set ai control key", "agent-root", "PUT", aiKey, `{"value":"admin"}`, true},
		{"agent cannot apply pending settings", "agent-root", "POST", "/api/v1/settings/runtime/apply", "", true},
		{"agent can read fence key", "agent-root", "GET", fence, "", false},
		{"agent can set unrelated key", "agent-root", "PUT", "/api/v1/settings/runtime/" + runtimesettings.KeyEmailLogDays, `{"value":30}`, false},
		{"human root can set fence key", "human-root", "PUT", fence, `{"value":true}`, false},
		{"human root can reset fence key", "human-root", "DELETE", fence, "", false},
		{"human root can apply", "human-root", "POST", "/api/v1/settings/runtime/apply", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, tokens := gateFixture(t, "admin", []string{"dev"})
			rec := gateDo(rt, tc.method, tc.target, tokens[tc.token], tc.body)
			refused := rec.Code == 403 && strings.Contains(rec.Body.String(), msgAgentNoSafety)
			if refused != tc.blocked {
				t.Fatalf("status = %d, body = %s, want refused=%v", rec.Code, rec.Body.String(), tc.blocked)
			}
			if !tc.blocked && rec.Code >= 400 && rec.Code != 501 && !strings.Contains(tc.target, "email") {
				t.Fatalf("status = %d, body = %s, want success", rec.Code, rec.Body.String())
			}
		})
	}
}
