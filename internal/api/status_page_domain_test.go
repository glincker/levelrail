package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/domaindoctor"
)

type statusDomainEdge struct{ status int }

func (e statusDomainEdge) Get(context.Context, string, string, string, string) (domaindoctor.HTTPResult, error) {
	return domaindoctor.HTTPResult{Status: e.status}, nil
}

func TestStatusPageDomain_CheckDNSAndRenew(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	rt.publicHost = "203.0.113.10"
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	rt.lookupHost = func(context.Context, string) ([]string, error) { return []string{"203.0.113.10"}, nil }
	rt.traffic.doctorProbes = &domaindoctor.Probes{HTTP: statusDomainEdge{status: http.StatusOK}}

	get := func() statusDomainResource {
		t.Helper()
		rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/status-page/domain", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get domain = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out statusDomainResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := get(); got.Route.State != statusRouteUnset || got.DNS != nil {
		t.Fatalf("unset = %+v", got)
	}
	for _, path := range []string{"/api/v1/status-page/domain/dns", "/api/v1/status-page/domain/cert/renew"} {
		if rec := apiDo(t, rt, cookie, http.MethodPost, path, ""); rec.Code != http.StatusConflict {
			t.Errorf("%s without a domain = %d, want 409", path, rec.Code)
		}
	}

	if rec := putStatusDomain(t, rt, cookie, "status.acme.dev"); rec.Code != http.StatusOK {
		t.Fatalf("set domain = %d, body = %s", rec.Code, rec.Body.String())
	}
	// A wildcard added later keeps the exact status route, so it is not a conflict.
	seedAppWithDomains(t, db, "*.acme.dev")
	got := get()
	if got.Route.State != statusRouteOK || got.DNS == nil || got.TLS == nil || got.HTTP == nil {
		t.Fatalf("configured = %+v", got)
	}
	if got.DNS.Status != domainCheckStatusConnected || !got.DNS.WildcardCovered || got.DNS.WildcardName != "*.acme.dev" {
		t.Errorf("dns = %+v", got.DNS)
	}
	if r := got.DNS.Record; r == nil || r.Type != "A" || r.Name != "status.acme.dev" || r.Value != "203.0.113.10" {
		t.Errorf("record = %+v", got.DNS.Record)
	}
	if got.HTTP.State != statusHTTPOK {
		t.Errorf("http = %+v", got.HTTP)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/domain/dns", `{}`); rec.Code != http.StatusOK {
		t.Errorf("dns preview = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/domain/cert/renew", ""); rec.Code != http.StatusAccepted {
		t.Errorf("renew = %d, body = %s", rec.Code, rec.Body.String())
	}

	in, err := db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	in.TLSTerminatedUpstream = true
	if err := db.UpdateIngressSettings(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.TLS.State != statusCertUpstream || !got.Ready {
		t.Errorf("upstream tls = %+v ready = %v", got.TLS, got.Ready)
	}
}
