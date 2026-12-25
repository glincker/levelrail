package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/cleanup"
)

func TestHistoryRulesRefuseAgentDelete(t *testing.T) {
	rt, db := newCleanupTestRouter(t)
	agent := createTestAgent(t, rt, loginTestSession(t, rt, db))

	for _, tc := range []struct {
		handler http.HandlerFunc
		body    string
	}{
		{rt.handleRunCleanup, `{}`},
		{rt.handleSetCleanupMode, `{"mode":"on"}`},
	} {
		r := bearerRequest(http.MethodPost, "/", tc.body, agent.Token)
		r.SetPathValue("id", cleanup.TargetFailedCalls)
		w := httptest.NewRecorder()
		tc.handler(w, r)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "agent tokens") {
			t.Errorf("agent call = %d %s", w.Code, w.Body.String())
		}
	}
}
