package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIaCPlanEstimate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := iacRequestBody(t, iacTestDocs, nil)

	var root iacPlanResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body), &root); code != http.StatusOK {
		t.Fatalf("plan status = %d", code)
	}
	e := root.Estimate
	if e == nil || len(e.Apps) != 1 || len(e.Cost) == 0 || e.Cost[0].DeltaUSD <= 0 || e.Capacity.AddedCPUMilli != 1000 {
		t.Fatalf("estimate = %+v", e)
	}

	tok := seedMatrixToken(t, db, "ro-tok", []string{AbilityRead})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apply/plan", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	var ro iacPlanResponse
	if code := iacCall(t, rt, req, &ro); code != http.StatusOK {
		t.Fatalf("read only plan status = %d", code)
	}
	if ro.Estimate == nil || ro.Estimate.Capacity.Verdict == "" || len(ro.Estimate.Capacity.Nodes) != 0 {
		t.Fatalf("read only estimate = %+v", ro.Estimate)
	}
}
