package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/store"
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

func TestDomainHTTPSCheckPublicCertsOff(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.publicHost = "203.0.113.7"
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	seedRunningApp(t, db, "shop.acme-shop.dev")
	if err := rt.ingressSettings.UpdateIngressSettings(t.Context(), store.IngressSettings{ACMEEmail: "ops@acme-shop.dev"}); err != nil {
		t.Fatal(err)
	}
	var called atomic.Bool
	rt.traffic.doctorProbes = &domaindoctor.Probes{
		DNS:  httpsCheckDNS{doctorFakeDNS: doctorFakeDNS{ips: []string{"203.0.113.7"}}},
		TLS:  doctorFakeTLS{called: &called},
		HTTP: doctorFakeTLS{called: &called},
	}
	mux := http.NewServeMux()
	rt.registerDomainHTTPSFixRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/domains/shop.acme-shop.dev/https-check", ""))
	var out httpsCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	offered := false
	for _, f := range out.Findings {
		if f.Fix == nil {
			continue
		}
		if f.Fix.ID == httpsFixRetry {
			t.Errorf("retry offered with public certificates off: %+v", f)
		}
		if f.Fix.ID == httpsFixPublic {
			offered = true
			if f.Fix.API != "PUT /api/v1/settings/ingress" || !strings.Contains(string(f.Fix.Body), `"acme_email":"ops@acme-shop.dev"`) {
				t.Errorf("fix is not one click: %+v", f.Fix)
			}
		}
	}
	if !offered {
		t.Errorf("no %s fix in %+v", httpsFixPublic, out.Findings)
	}
}

func TestDomainHTTPSCheckApplyFixes(t *testing.T) {
	blockingCAA := []domaindoctor.CAARecord{{Name: "acme-shop.dev", Tag: "issue", Value: "other-ca.test"}}
	cases := []struct {
		name, ip, fixID   string
		caa               []domaindoctor.CAARecord
		connected         bool
		wantAPI, wantBody string
		wantReplaced      string
	}{
		{name: "caa without zone", ip: "203.0.113.7", fixID: httpsFixCAA, caa: blockingCAA},
		{name: "caa with zone", ip: "203.0.113.7", fixID: httpsFixCAA, caa: blockingCAA, connected: true,
			wantAPI: "POST /api/v1/dns/zones/acme-shop.dev/records?provider=cloudflare", wantBody: `0 issue \"letsencrypt.org\"`},
		{name: "dns replaces the record", ip: "198.51.100.4", fixID: httpsFixDNS, connected: true,
			wantAPI: "PUT /api/v1/dns/zones/acme-shop.dev/records?provider=cloudflare", wantBody: `"expected_values":["203.0.113.1"]`, wantReplaced: "203.0.113.1"},
		{name: "dns without zone", ip: "198.51.100.4", fixID: httpsFixDNS},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newFakeZoneProvider()
			// Reserved names such as example.com are never CAA checked.
			p.zones[0].Name = "acme-shop.dev"
			if !tc.connected {
				p = nil
			}
			rt, db, cookie := newDNSZoneTestRouter(t, p)
			rt.publicHost = "203.0.113.7"
			rt.detectPublicIPs = func(context.Context) []string { return nil }
			seedRunningApp(t, db, "www.acme-shop.dev")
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
			mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/domains/www.acme-shop.dev/https-check", ""))
			var out httpsCheckResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			var fix *httpsFix
			for i := range out.Findings {
				if f := out.Findings[i].Fix; f != nil && f.ID == tc.fixID {
					fix = f
				}
			}
			if fix == nil {
				t.Fatalf("no %s fix in %+v", tc.fixID, out.Findings)
			}
			if fix.API != tc.wantAPI || fix.Replaces != tc.wantReplaced || !strings.Contains(string(fix.Body), tc.wantBody) {
				t.Errorf("fix = %+v body %s", fix, fix.Body)
			}
		})
	}
}

func TestHTTPSStrictApply(t *testing.T) {
	for _, tc := range []struct {
		name         string
		held, member bool
		wantAPI      string
		wantReadZone bool
	}{
		{name: "host without a certificate", wantReadZone: true},
		{name: "public certificate held here", held: true, wantReadZone: true, wantAPI: "PUT /api/v1/cloudflare/zones/" + testZone + "/security"},
		{name: "no cloudflare view", held: true, member: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &securityFake{}
			f.install(t)
			rt, db := newTestRouter(t)
			rt.cloudflareHub = consoleHubFake{}
			cookie := loginTestSession(t, rt, db)
			seedAppWithDomain(t, db)
			if tc.held {
				seedPublicCert(t, db, "www.example.com")
			}
			if tc.member {
				if err := db.CreateUser(t.Context(), store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
				cookie = sessionCookieForTest(t, rt, "member")
			}
			fd := &httpsFinding{Fix: &httpsFix{ID: httpsFixProxyMode, Record: httpsProxyModeText}}
			if err := rt.httpsStrictApply(authedRequest(t, cookie, http.MethodGet, "/", ""), "www.example.com", fd); err != nil {
				t.Fatal(err)
			}
			if fd.Fix == nil || fd.Fix.API != tc.wantAPI || fd.Fix.Record != httpsProxyModeText {
				t.Fatalf("fix = %+v", fd.Fix)
			}
			if tc.wantAPI != "" && (fd.Fix.Zone != "example.com" || strings.Join(fd.Fix.Hosts, ",") != "www.example.com") {
				t.Errorf("zone %q hosts %v", fd.Fix.Zone, fd.Fix.Hosts)
			}
			if got := f.recordReads > 0; got != tc.wantReadZone {
				t.Errorf("dns records read = %v, want %v", got, tc.wantReadZone)
			}
		})
	}
}

func TestPortOwnerAdviceNamesOnlySeenHolders(t *testing.T) {
	c := &httpsCheckRun{}
	c.portFinding("port443", "443", "", domaindoctor.StateFail, "connection refused")
	if strings.Contains(c.findings[0].Message, "else") || strings.Contains(c.findings[0].Message, "container") {
		t.Errorf("message implies another owner: %q", c.findings[0].Message)
	}
	c.facts.PortHolders = []domaindoctor.PortHolder{{Port: 443, Container: "edge"}}
	if got := c.portOwnerAdvice("443"); !strings.Contains(got, "edge") {
		t.Errorf("advice = %q, want the holder named", got)
	}
}
