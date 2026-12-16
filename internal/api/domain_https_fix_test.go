package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/domaindoctor"
)

type httpsCheckDNS struct {
	doctorFakeDNS
	caa []domaindoctor.CAARecord
}

func (d httpsCheckDNS) CAA(context.Context, string) ([]domaindoctor.CAARecord, error) {
	return d.caa, nil
}

func TestDomainHTTPSCheck(t *testing.T) {
	blockingCAA := []domaindoctor.CAARecord{{Name: "acme-shop.dev", Tag: "issue", Value: "other-ca.test"}}
	cases := []struct {
		name, domain, ip  string
		caa               []domaindoctor.CAARecord
		findingID, fixID  string
		severity, wantRec string
	}{
		{"caa blocks issuer", "shop.acme-shop.dev", "203.0.113.7", blockingCAA, "caa", httpsFixCAA, httpsError, `acme-shop.dev CAA 0 issue "letsencrypt.org"`},
		{"cloudflare proxy", "shop.acme-shop.dev", "104.16.0.1", nil, "proxy", httpsFixProxyMode, httpsWarn, httpsProxyModeText},
		{"wrong address", "shop.acme-shop.dev", "198.51.100.4", nil, domaindoctor.IDDNSPointsHere, httpsFixDNS, httpsError, "shop.acme-shop.dev A 203.0.113.7"},
		{"internal name", "shop.lan", "203.0.113.7", blockingCAA, "internal_name", "", httpsOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.publicHost = "203.0.113.7"
			rt.detectPublicIPs = func(context.Context) []string { return nil }
			seedRunningApp(t, db, tc.domain)
			s, err := db.GetIngressSettings(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			s.ACMEEnabled, s.ACMEEmail = true, "ops@example.org"
			if err := db.UpdateIngressSettings(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			var called atomic.Bool
			rt.traffic.doctorProbes = &domaindoctor.Probes{
				DNS:  httpsCheckDNS{doctorFakeDNS: doctorFakeDNS{ips: []string{tc.ip}}, caa: tc.caa},
				TLS:  doctorFakeTLS{called: &called},
				HTTP: doctorFakeTLS{called: &called},
			}
			mux := http.NewServeMux()
			rt.registerDomainHTTPSFixRoutes(mux)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/domains/"+tc.domain+"/https-check", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			var out httpsCheckResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			var got *httpsFinding
			for i := range out.Findings {
				if out.Findings[i].ID == tc.findingID {
					got = &out.Findings[i]
				}
				if tc.name == "internal name" && out.Findings[i].ID == "caa" {
					t.Error("internal names must not be CAA checked")
				}
			}
			if got == nil || got.Severity != tc.severity {
				t.Fatalf("finding %s = %+v in %+v", tc.findingID, got, out.Findings)
			}
			if tc.fixID != "" && (got.Fix == nil || got.Fix.ID != tc.fixID || got.Fix.Record != tc.wantRec) {
				t.Errorf("fix = %+v", got.Fix)
			}
		})
	}
}
