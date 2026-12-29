package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteAgentRefusalNamesReasonAndNextStep(t *testing.T) {
	cases := []struct {
		name         string
		status       int
		msg          string
		reason, next string
	}{
		{"scope", http.StatusForbidden, msgAgentOutOfScope, agentReasonOutOfScope, agentNextNarrow},
		{"safeguard", http.StatusForbidden, msgAgentNoLift, agentReasonHumanOnly, agentNextAskPerson},
		{"cap", http.StatusTooManyRequests, "daily deploy cap reached", agentReasonCapReached, agentNextWait},
		{"unknown", http.StatusForbidden, "something new", agentReasonRefused, agentNextAskPerson},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeAgentRefusal(rec, tc.status, tc.msg)
			var got agentRefusalBody
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tc.status || got.Error != tc.msg || got.Code != errorCodeForStatus(tc.status) || got.ReasonCode != tc.reason || got.Next != tc.next {
				t.Fatalf("got %d %+v", rec.Code, got)
			}
		})
	}
}
