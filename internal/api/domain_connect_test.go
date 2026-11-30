package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/domainconnect"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type dcFakeKeys struct{ SecretSetter }

func (dcFakeKeys) DeriveKey(string) []byte { return []byte("0123456789abcdef0123456789abcdef") }

type dcFakeDisc struct {
	d   *domainconnect.Discovery
	err error
}

func (f dcFakeDisc) Discover(context.Context, string) (*domainconnect.Discovery, error) {
	return f.d, f.err
}

const dcBase = "/api/v1/domains/app.example.com/dns/connect"

func domainConnectFixture(t *testing.T, on bool) *goLiveFixture {
	t.Helper()
	f := newGoLiveFixture(t, "203.0.113.5")
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	f.rt.secrets = dcFakeKeys{}
	f.rt.publicDashboardURL = "https://dash.example.com"
	f.rt.dcState.disc = dcFakeDisc{d: &domainconnect.Discovery{
		Domain: "app.example.com", Zone: "example.com", Host: "app", ProviderID: "fake.test", ProviderName: "Fake DNS", SyncAvailable: true,
	}}
	f.rt.dcState.lookup = func(context.Context, string) (dcExisting, error) { return dcExisting{}, nil }
	if on {
		for k, v := range map[string]string{
			runtimesettings.KeyDomainConnectEnabled:    `true`,
			runtimesettings.KeyDomainConnectSignerURL:  `"https://signer.example.net/dc"`,
			runtimesettings.KeyDomainConnectProviderID: `"levelrail.test"`,
		} {
			if _, err := f.rt.runtimeSettings.Set(context.Background(), k, json.RawMessage(v), "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return f
}

func dcStart(t *testing.T, f *goLiveFixture, body string) (*httptest.ResponseRecorder, domainConnectStartResponse) {
	t.Helper()
	rec := f.do(t, http.MethodPost, dcBase+"/start", body)
	var out domainConnectStartResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestDomainConnectStartFlagOff(t *testing.T) {
	f := domainConnectFixture(t, false)
	if rec, _ := dcStart(t, f, `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	rec := f.do(t, http.MethodGet, dcBase+"/status", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("status route = %d %s", rec.Code, rec.Body.String())
	}
}

func TestDomainConnectStartBuildsSignerURL(t *testing.T) {
	f := domainConnectFixture(t, true)
	rec, out := dcStart(t, f, `{"kind":"app"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	u, err := url.Parse(out.URL)
	if err != nil || u.Host != "signer.example.net" || u.Query().Get("ip") != "203.0.113.5" || u.Query().Get("domain") != "example.com" || u.Query().Get("host") != "app" {
		t.Fatalf("signer url = %q err %v", out.URL, err)
	}
	if !strings.HasPrefix(u.Query().Get("return_url"), "https://dash.example.com/api/v1/domains/dns/connect/return") || out.ProviderName != "Fake DNS" {
		t.Fatalf("return url or provider wrong: %+v", out)
	}
	if rec, _ := dcStart(t, f, `{"kind":"bogus"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad kind = %d", rec.Code)
	}
}

func TestDomainConnectStartNoProviderSupport(t *testing.T) {
	f := domainConnectFixture(t, true)
	f.rt.dcState.disc = dcFakeDisc{err: domainconnect.ErrNotSupported}
	if rec, _ := dcStart(t, f, `{}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestDomainConnectStartConflictNeedsConfirm(t *testing.T) {
	f := domainConnectFixture(t, true)
	f.rt.dcState.lookup = func(context.Context, string) (dcExisting, error) {
		return dcExisting{Addrs: []string{"198.51.100.9"}}, nil
	}
	rec, out := dcStart(t, f, `{}`)
	if rec.Code != http.StatusConflict || !out.NeedsConfirm || len(out.Conflicts) != 1 || out.Conflicts[0].Value != "198.51.100.9" || out.URL != "" {
		t.Fatalf("unconfirmed = %d %+v", rec.Code, out)
	}
	if rec, out := dcStart(t, f, `{"confirm":true}`); rec.Code != http.StatusOK || out.URL == "" {
		t.Fatalf("confirmed = %d %s", rec.Code, rec.Body.String())
	}
	// The same address is no change, so no confirmation is asked.
	f.rt.dcState.lookup = func(context.Context, string) (dcExisting, error) {
		return dcExisting{Addrs: []string{"203.0.113.5"}}, nil
	}
	if rec, _ := dcStart(t, f, `{}`); rec.Code != http.StatusOK {
		t.Fatalf("same ip = %d", rec.Code)
	}
}

func TestDomainConnectStartRateLimit(t *testing.T) {
	f := domainConnectFixture(t, true)
	if _, err := f.rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyDomainConnectStartRate, json.RawMessage(`1`), "test"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := dcStart(t, f, `{}`); rec.Code != http.StatusOK {
		t.Fatalf("first = %d", rec.Code)
	}
	if rec, _ := dcStart(t, f, `{}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second = %d", rec.Code)
	}
}

func dcReturnTarget(t *testing.T, f *goLiveFixture) string {
	t.Helper()
	_, out := dcStart(t, f, `{}`)
	u, err := url.Parse(out.URL)
	if err != nil {
		t.Fatal(err)
	}
	return domainConnectReturnPath + "?state=" + url.QueryEscape(u.Query().Get("state"))
}

func TestDomainConnectReturnBadState(t *testing.T) {
	f := domainConnectFixture(t, true)
	for name, target := range map[string]string{
		"missing":  domainConnectReturnPath,
		"garbage":  domainConnectReturnPath + "?state=abc.def",
		"tampered": strings.Replace(dcReturnTarget(t, f), "state=", "state=x", 1),
	} {
		if rec := f.do(t, http.MethodGet, target, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestDomainConnectReturnExpiredAndReplay(t *testing.T) {
	f := domainConnectFixture(t, true)
	target := dcReturnTarget(t, f)
	rec := f.do(t, http.MethodGet, target, "")
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "domain_connect=returned") {
		t.Fatalf("first return = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := f.do(t, http.MethodGet, target, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("replay = %d", rec.Code)
	}
	target = dcReturnTarget(t, f)
	f.rt.dcState.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if rec := f.do(t, http.MethodGet, target, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expired = %d", rec.Code)
	}
}

func TestDomainConnectAudit(t *testing.T) {
	f := domainConnectFixture(t, true)
	target := dcReturnTarget(t, f)
	rec := f.do(t, http.MethodGet, target+"&error="+url.QueryEscape("access_denied"), "")
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "domain_connect=error") {
		t.Fatalf("return = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if st := f.do(t, http.MethodGet, dcBase+"/status", ""); !strings.Contains(st.Body.String(), "access_denied") {
		t.Fatalf("status lacks provider error: %s", st.Body.String())
	}
	actions := previewAuditActions(t, f)
	if !hasAction(actions, auditDomainConnectStart) || !hasAction(actions, auditDomainConnectReturn) {
		t.Fatalf("audit actions = %v", actions)
	}
	// The fixture's DNS check passes, so polling audits verified, and only once.
	f.do(t, http.MethodGet, dcBase+"/status", "")
	n := 0
	for _, a := range previewAuditActions(t, f) {
		if a == auditDomainConnectVerified {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("verified audit rows = %d, want 1", n)
	}
}

func TestDomainConnectRootOnly(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(string) (string, bool) { return "", false })
	for _, role := range []string{store.TeamRoleAdmin, store.TeamRoleDeveloper, store.TeamRoleViewer} {
		for _, c := range []struct{ method, path string }{
			{http.MethodPost, dcBase + "/start"},
			{http.MethodGet, dcBase + "/status"},
			{http.MethodGet, domainConnectReturnPath},
		} {
			rec := httptest.NewRecorder()
			f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[role], c.method, c.path, ""))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s = %d", role, c.method, c.path, rec.Code)
			}
		}
	}
}
