package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestUseTLSLibraryForDashboard(t *testing.T) {
	var served string
	var dialErr error
	oldDial, oldUnit, oldPause := tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause
	tlsSwapDial = func(context.Context, string, string) (string, error) { return served, dialErr }
	tlsSwapTimeUnit, tlsSwapPause = 10*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause = oldDial, oldUnit, oldPause })

	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	rt.doctorHTTPSPort = 8443
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.home.corp"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/tls/library/" + c.ID + "/dashboard"
	primary := func() string {
		s, err := db.GetIngressSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s.PrimaryDomain
	}
	status := func() httpsStatusResource {
		var out httpsStatusResource
		rec := tlsLibraryDo(t, rt, cookie, http.MethodGet, "/api/v1/settings/ingress/https", "")
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	if s := status(); s.OwnCertSuggestion == nil || s.OwnCertSuggestion.Domain != "levelrail.home.corp" || s.OwnCertSuggestion.CertID != c.ID {
		t.Fatalf("suggestion = %+v", s.OwnCertSuggestion)
	}

	member := storeUserWithAbilitiesForTest(t, db, "member@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	if rec := tlsLibraryDo(t, rt, sessionCookieForTest(t, rt, member.ID), http.MethodPost, path, `{}`); rec.Code != http.StatusForbidden || primary() != "" {
		t.Fatalf("member = %d %s", rec.Code, rec.Body.String())
	}

	if rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, path, `{"domain":"other.corp"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("uncovered = %d %s", rec.Code, rec.Body.String())
	}

	rec = tlsLibraryDo(t, rt, cookie, http.MethodPost, path, `{"dry_run":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "levelrail.home.corp") || primary() != "" {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body.String())
	}

	served, dialErr = "", errors.New("connection refused")
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPost, path, `{}`)
	var failed tlsDashboardCertFailedResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &failed)
	if rec.Code != http.StatusBadGateway || !failed.RolledBack || primary() != "" {
		t.Fatalf("failing check = %d %s (primary %q)", rec.Code, rec.Body.String(), primary())
	}
	assertTLSLibraryAudit(t, db, auditActionTLSLibraryDashboardRolledBack, http.StatusBadGateway)

	served, dialErr = pemFingerprint(t, certPEM), nil
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPost, path, `{}`)
	var ok tlsDashboardCertResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &ok)
	if rec.Code != http.StatusOK || ok.Domain != "levelrail.home.corp" || len(ok.SwapCheck) != 1 || !ok.SwapCheck[0].OK || primary() != "levelrail.home.corp" {
		t.Fatalf("passing check = %d %s", rec.Code, rec.Body.String())
	}
	assertTLSLibraryAudit(t, db, auditActionTLSLibraryDashboard, http.StatusOK)
	if s := status(); s.Source != dashboardSourceOwn || s.OwnCert == nil || s.OwnCert.CertID != c.ID || s.OwnCertSuggestion != nil {
		t.Fatalf("status after assign = %+v", s)
	}
	var list tlsLibraryListResponse
	_ = json.Unmarshal(tlsLibraryDo(t, rt, cookie, http.MethodGet, "/api/v1/tls/library", "").Body.Bytes(), &list)
	if list.DashboardHost != "levelrail.home.corp" || len(list.Items) != 1 || len(list.Items[0].ServedHosts) != 1 {
		t.Fatalf("list = %+v", list)
	}

	// Half done: the host already is the dashboard, so a failed check has nothing to restore.
	served, dialErr = "", errors.New("connection refused")
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPost, path, `{}`)
	failed = tlsDashboardCertFailedResponse{}
	_ = json.Unmarshal(rec.Body.Bytes(), &failed)
	if rec.Code != http.StatusBadGateway || failed.RolledBack || primary() != "levelrail.home.corp" {
		t.Fatalf("same host failing check = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAccessSetupLocalDomainNames(t *testing.T) {
	rt, db := newFixitRouter(t)
	cookie := loginTestSession(t, rt, db)
	put := func(domain string) (int, string) {
		rec := tlsLibraryDo(t, rt, cookie, http.MethodPut, "/api/v1/setup/access", `{"domain":"`+domain+`"}`)
		return rec.Code, rec.Body.String()
	}
	if code, body := put("app.corp"); code != http.StatusOK {
		t.Fatalf("local name = %d %s", code, body)
	}
	for domain, want := range map[string]string{
		"10.0.0.5":        "IP address",
		"*.example.com":   "wildcard such as",
		"10-0-0-5.nip.io": "wildcard DNS service",
		"bad_name.corp":   "not a valid host name",
	} {
		if code, body := put(domain); code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Fatalf("%s = %d %s", domain, code, body)
		}
	}
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyIngressAllowLocalDomains, json.RawMessage(`false`), "test"); err != nil {
		t.Fatal(err)
	}
	if code, body := put("app.corp"); code != http.StatusBadRequest || !strings.Contains(body, "ingress.allow_local_domains") {
		t.Fatalf("local name turned off = %d %s", code, body)
	}
	if code, body := put("levelrail.acme-corp.dev"); code != http.StatusOK {
		t.Fatalf("public name = %d %s", code, body)
	}
}

func TestSuggestDashboardDomainPrefersWildcardName(t *testing.T) {
	cases := []struct {
		sans    []string
		current []string
		want    string
	}{
		{[]string{"*.home.corp", "home.corp"}, nil, "levelrail.home.corp"},
		{[]string{"home.corp", "*.home.corp", "*.apps.home.corp"}, nil, "levelrail.apps.home.corp"},
		{[]string{"*.home.corp"}, []string{"panel.lab.corp"}, "panel.home.corp"},
		{[]string{"*.home.corp", "home.corp"}, []string{"home.corp"}, "home.corp"},
		{[]string{"portal.home.corp"}, nil, "portal.home.corp"},
	}
	for _, c := range cases {
		if got := suggestDashboardDomain(c.sans, c.current...); got != c.want {
			t.Errorf("suggestDashboardDomain(%v, %v) = %q, want %q", c.sans, c.current, got, c.want)
		}
	}
}

func TestDashboardCertSwitchesDoNotInterleave(t *testing.T) {
	var inFlight, peak atomic.Int32
	var fingerprint string
	oldDial, oldUnit, oldPause := tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause
	tlsSwapDial = func(context.Context, string, string) (string, error) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		if n > peak.Load() {
			peak.Store(n)
		}
		time.Sleep(20 * time.Millisecond)
		return fingerprint, nil
	}
	tlsSwapTimeUnit, tlsSwapPause = 50*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause = oldDial, oldUnit, oldPause })

	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	rt.doctorHTTPSPort = 8443
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.home.corp"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	fingerprint = pemFingerprint(t, certPEM)
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library/"+c.ID+"/dashboard", `{"domain":"l`+strconv.Itoa(i)+`.home.corp"}`).Code
		}(i)
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("switch %d = %d", i, code)
		}
	}
	if peak.Load() != 1 {
		t.Fatalf("handshake checks overlapped: peak %d", peak.Load())
	}
	assertTLSLibraryAudit(t, db, auditActionTLSLibraryDashboardPending, http.StatusAccepted)
}

func TestDashboardCertStatusHidesNamesFromNonRoot(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.home.corp"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	ctx := context.Background()
	s, _ := db.GetIngressSettings(ctx)
	s.PrimaryDomain = "levelrail.home.corp"
	if err := db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	rec := tlsLibraryDo(t, rt, sessionCookieForTest(t, rt, reader.ID), http.MethodGet, "/api/v1/settings/ingress/https", "")
	var out httpsStatusResource
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusOK || out.Source != dashboardSourceOwn || out.OwnCert != nil || out.OwnCertSuggestion != nil {
		t.Fatalf("reader status = %d %s", rec.Code, rec.Body.String())
	}
	rec = tlsLibraryDo(t, rt, cookie, http.MethodGet, "/api/v1/settings/ingress/https", "")
	out = httpsStatusResource{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.OwnCert == nil {
		t.Fatalf("root status = %s", rec.Body.String())
	}
}

func TestLocalDomainsOffStillAllowsCoveredNames(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithFixit(db), WithDomainTLSCertSecrets(newFakeDomainTLSCertSecrets()))
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.home.corp"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	if rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM})); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyIngressAllowLocalDomains, json.RawMessage(`false`), "test"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPut, "/api/v1/setup/access", `{"domain":"new.home.corp"}`, http.StatusOK},
		{http.MethodPut, "/api/v1/setup/access", `{"domain":"app.lab.corp"}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/settings/ingress", `{"primary_domain":"panel.lab.corp"}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/settings/ingress", `{"primary_domain":"panel.home.corp"}`, http.StatusOK},
	} {
		if rec := tlsLibraryDo(t, rt, cookie, tc.method, tc.path, tc.body); rec.Code != tc.want {
			t.Fatalf("%s %s = %d %s", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
}
