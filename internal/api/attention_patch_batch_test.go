package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPatchBatchAttentionItems(t *testing.T) {
	rt, _ := newTestRouter(t)
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil))
	cases := []struct {
		name    string
		batch   patchBatch
		subject string
		detail  string
	}{
		{"failed", patchBatch{Status: patchRunFailed, Servers: []patchBatchServer{
			{Name: "a", Status: patchRunSucceeded},
			{Name: "b", Status: patchRunFailed, Error: "apt failed"},
		}}, "b", "apt failed"},
		{"stopped", patchBatch{Status: patchBatchStopped, Servers: []patchBatchServer{
			{Name: "a", Status: patchRunSucceeded},
			{Name: "b", Status: patchBatchSkipped},
		}}, "b", "stopped before 1 server(s) were updated"},
		{"newer success clears it", patchBatch{Status: patchRunSucceeded, Servers: []patchBatchServer{
			{Name: "b", Status: patchRunSucceeded},
		}}, "", ""},
	}
	for _, tc := range cases {
		if err := rt.savePatchBatch(context.Background(), tc.batch); err != nil {
			t.Fatalf("%s: save: %v", tc.name, err)
		}
		if got := rt.patchBatchAttentionItems(req, []string{AbilityRead}); got != nil {
			t.Fatalf("%s: read only caller got %+v", tc.name, got)
		}
		got := rt.patchBatchAttentionItems(req, []string{AbilityRoot})
		if tc.subject == "" {
			if len(got) != 0 {
				t.Errorf("%s: items = %+v, want none", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].Subject != tc.subject || got[0].Params["reason"] != tc.detail {
			t.Errorf("%s: items = %+v", tc.name, got)
		}
	}
}
