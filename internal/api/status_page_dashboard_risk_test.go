package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusDomainNeedsConfirmationFromTunnelOrigin(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 100)
	put := func(extra string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"custom_domain":"lab-tunnel.acme.dev"`+extra+`}`)
		req.Host = "localhost:8080"
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := put(""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), errCodeDashboardRisk) {
		t.Fatalf("unconfirmed = %d %s", rec.Code, rec.Body.String())
	}
	if rec := put(`,"confirm_dashboard_risk":true`); rec.Code != http.StatusOK {
		t.Fatalf("confirmed = %d %s", rec.Code, rec.Body.String())
	}

	reached := false
	h := rt.StatusHostHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/apps", nil)
	req.Host = "lab-tunnel.acme.dev"
	h.ServeHTTP(httptest.NewRecorder(), req)
	if reached {
		t.Fatal("a visitor without a session reached the dashboard on the status host")
	}
	req.AddCookie(cookie)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if reached {
		t.Fatal("a session cookie opened the dashboard on the public status host")
	}
}
