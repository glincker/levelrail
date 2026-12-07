package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fleetReq(t *testing.T, rt *Router, c *http.Cookie, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, target, body))
	return rec
}

func TestNodeCertFleet_ListAndBulkRenew(t *testing.T) {
	rt, db := newTestRouter(t)
	trust := &fakeTrustControl{}
	WithNodeTrustControl(trust)(rt)
	WithAgentCANotAfter(time.Now().Add(3000 * 24 * time.Hour))(rt)
	cookie := loginTestSession(t, rt, db)
	seedCertNode(t, db, "far", 60*24*time.Hour, "")
	seedCertNode(t, db, "soon", 10*24*time.Hour, "")
	seedCertNode(t, db, "mid", 15*24*time.Hour, "")

	rec := fleetReq(t, rt, cookie, http.MethodGet, "/api/v1/nodes/certificates", "")
	var fleet nodeCertFleetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fleet); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	var order []string
	for _, c := range fleet.Certificates {
		order = append(order, c.Name)
	}
	if got := strings.Join(order, ","); got != "name-soon,name-mid,name-far,agent CA" {
		t.Fatalf("order = %s, want soonest first with the CA last", got)
	}

	// Omitted dry_run must not change anything.
	rec = fleetReq(t, rt, cookie, http.MethodPost, "/api/v1/nodes/certificates/renew", `{}`)
	var res nodeCertBulkRenewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.DryRun || res.Requested != 0 || len(trust.asked) != 0 {
		t.Fatalf("dry run = %+v asked=%v (%v)", res, trust.asked, err)
	}

	rec = fleetReq(t, rt, cookie, http.MethodPost, "/api/v1/nodes/certificates/renew", `{"dry_run":false}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Requested != 2 || len(trust.asked) != 2 || len(trust.events) != 2 {
		t.Fatalf("apply = %+v asked=%v events=%d (%v)", res, trust.asked, len(trust.events), err)
	}
	for _, id := range trust.asked {
		if id == "far" {
			t.Fatalf("node outside the warning window was touched")
		}
	}
}

func TestNodeCertFleet_NonRootRefusedAndCAHidden(t *testing.T) {
	rt, db := newTestRouter(t)
	WithNodeTrustControl(&fakeTrustControl{})(rt)
	WithAgentCANotAfter(time.Now().Add(24 * time.Hour))(rt)
	seedCertNode(t, db, "soon", 10*24*time.Hour, "")
	reader := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead}).ID)

	rec := fleetReq(t, rt, reader, http.MethodGet, "/api/v1/nodes/certificates", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-root list = %d, want 403", rec.Code)
	}
	if rec := fleetReq(t, rt, reader, http.MethodPost, "/api/v1/nodes/certificates/renew", `{"dry_run":false}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root renew = %d, want 403", rec.Code)
	}
}
