package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSPReportCountsWithoutQueryAndIsRateLimited(t *testing.T) {
	rt, _ := newTestRouter(t)
	body := `{"csp-report":{"violated-directive":"img-src 'self'","blocked-uri":"https://x.example/a.png?token=secret"}}`
	for range cspReportPerMinute + 5 {
		rec := httptest.NewRecorder()
		rt.handleCSPReport(rec, httptest.NewRequest(http.MethodPost, "/api/v1/csp-report", strings.NewReader(body)))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	got := rt.cspReports.list()
	if len(got) != 1 || got[0].Blocked != "https://x.example" || got[0].Count != cspReportPerMinute {
		t.Fatalf("reports = %+v", got)
	}
}

func TestCSPReportPerClientAndKnownDirectivesAndEviction(t *testing.T) {
	rt, _ := newTestRouter(t)
	send := func(ip, directive, host string) {
		body := fmt.Sprintf(`{"csp-report":{"effective-directive":%q,"blocked-uri":"https://%s/a"}}`, directive, host)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/csp-report", strings.NewReader(body))
		req.RemoteAddr = ip + ":1234"
		rt.handleCSPReport(httptest.NewRecorder(), req)
	}
	send("192.0.2.1", "made-up-src", "x.example")
	for range cspReportPerMinute * 2 {
		send("192.0.2.1", "img-src", "noisy.example")
	}
	send("192.0.2.2", "img-src", "other.example")
	if got := rt.cspReports.list(); len(got) != 2 {
		t.Fatalf("reports = %+v", got)
	}
	for i := range cspReportMaxKeys {
		rt.cspReports.add(cspViolation{Directive: "img-src", Blocked: fmt.Sprint(i)})
	}
	got := rt.cspReports.list()
	for _, v := range got {
		if v.Blocked == "https://noisy.example" {
			t.Fatal("oldest key was not evicted")
		}
	}
	if len(got) != cspReportMaxKeys {
		t.Fatalf("len = %d", len(got))
	}
}
