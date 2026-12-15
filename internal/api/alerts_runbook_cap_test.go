package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestHandleCreateAlertRule_RunbookCap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		runbook  string
		wantCode int
	}{
		{"at the default limit", strings.Repeat("r", 2000), http.StatusCreated},
		{"one over the limit", strings.Repeat("r", 2001), http.StatusBadRequest},
		{"multibyte counts runes not bytes", strings.Repeat("é", 2000), http.StatusCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db, _ := newTestRouterWithAlerting(t)
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			body, err := json.Marshal(map[string]any{
				"name": "high cpu", "kind": "threshold", "metric": "cpu_percent", "comparator": ">", "threshold": 80,
				"for_duration": "2m", "notify_url": "https://example.com/hook", "notify_kind": "slack", "enabled": true,
				"runbook": tt.runbook,
			})
			if err != nil {
				t.Fatal(err)
			}
			rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts", string(body))
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d, body = %.200s", rec.Code, tt.wantCode, rec.Body.String())
			}
			if tt.wantCode == http.StatusBadRequest && !strings.Contains(rec.Body.String(), "at most 2000") {
				t.Errorf("body = %.200s, want the limit named", rec.Body.String())
			}
		})
	}
}
