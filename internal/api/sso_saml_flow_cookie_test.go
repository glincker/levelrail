package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// flowJar keeps flow cookies by path the way a browser does, so two Set-Cookie
// headers with the same name and path replace each other.
type flowJar map[string]string

func (j flowJar) take(rec *httptest.ResponseRecorder) {
	for _, c := range rec.Result().Cookies() {
		if c.Name != samlFlowCookie {
			continue
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		if c.MaxAge < 0 {
			delete(j, path)
			continue
		}
		j[path] = c.Value
	}
}

func (j flowJar) send(req *http.Request) {
	for path, v := range j {
		if strings.HasPrefix(req.URL.Path, path) {
			req.AddCookie(&http.Cookie{Name: samlFlowCookie, Value: v}) //nolint:gosec // request cookie, attributes only apply to Set-Cookie
		}
	}
}

func (h *samlHarness) addConnection(name string) string {
	h.t.Helper()
	rec := h.admin2(http.MethodPost, "/api/v1/sso/saml/connections", map[string]any{
		"name": name, "enabled": true, "idp_entity_id": samlTestIDP, "idp_sso_url": samlTestIDPSSO,
		"idp_certificates": h.idp.CertPEM(), "jit_provisioning": true, "default_role_id": "role_viewer",
		"email_attribute": "email", "name_attribute": "displayName", "allowed_domains": []string{"example.org"},
	})
	if rec.Code != http.StatusCreated {
		h.t.Fatalf("create connection: %d %s", rec.Code, rec.Body)
	}
	var res samlConnectionResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		h.t.Fatal(err)
	}
	return res.ID
}

func (h *samlHarness) pendingRequest(connID string) string {
	h.t.Helper()
	h.rt.samlFlows.mu.Lock()
	defer h.rt.samlFlows.mu.Unlock()
	for _, f := range h.rt.samlFlows.pending {
		if f.connectionID == connID {
			return f.requestID
		}
	}
	h.t.Fatalf("no pending request for %s", connID)
	return ""
}

func (h *samlHarness) browserGet(jar flowJar, req *http.Request) {
	h.t.Helper()
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		h.t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	jar.take(rec)
}

func (h *samlHarness) browserACS(jar flowJar, connID, nameID, email string) *httptest.ResponseRecorder {
	h.t.Helper()
	prev := h.connID
	h.connID = connID
	defer func() { h.connID = prev }()
	form := url.Values{"SAMLResponse": {h.respond(h.pendingRequest(connID), nameID, email)}}
	req := httptest.NewRequest(http.MethodPost, samlPathPrefix+connID+"/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://idp.example.test")
	req.TLS = &tls.ConnectionState{}
	jar.send(req)
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	jar.take(rec)
	return rec
}

func TestSAMLConcurrentFlowsOnTwoConnectionsBothComplete(t *testing.T) {
	h := newSAMLHarness(t, nil)
	a, b := h.connID, h.addConnection("Second")
	jar := flowJar{}
	h.browserGet(jar, httptest.NewRequest(http.MethodGet, samlPathPrefix+a+"/login", nil))
	h.browserGet(jar, httptest.NewRequest(http.MethodGet, samlPathPrefix+b+"/login", nil))
	wantSAMLSession(t, h, h.browserACS(jar, a, "nid-a", "a@example.com"))
	wantSAMLSession(t, h, h.browserACS(jar, b, "nid-b", "b@example.org"))
}

func TestSAMLTestRunDuringLoginKeepsTheLogin(t *testing.T) {
	h := newSAMLHarness(t, nil)
	a, b := h.connID, h.addConnection("Second")
	jar := flowJar{}
	h.browserGet(jar, httptest.NewRequest(http.MethodGet, samlPathPrefix+a+"/login", nil))
	h.browserGet(jar, authedRequest(t, h.admin, http.MethodGet, "/api/v1/sso/saml/connections/"+b+"/test/start", ""))
	wantSAMLSession(t, h, h.browserACS(jar, a, "nid-a", "a@example.com"))
}

func TestSAMLFlowCookieClearedOnItsOwnPath(t *testing.T) {
	h := newSAMLHarness(t, nil)
	jar := flowJar{}
	h.browserGet(jar, httptest.NewRequest(http.MethodGet, samlPathPrefix+h.connID+"/login", nil))
	rec := h.browserACS(jar, h.connID, "nid-c", "c@example.com")
	wantSAMLSession(t, h, rec)
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == samlFlowCookie {
			cleared = c.MaxAge < 0 && c.Path == samlPathPrefix+h.connID+"/acs" && c.Secure && c.HttpOnly && c.SameSite == http.SameSiteNoneMode
		}
	}
	if !cleared || len(jar) != 0 {
		t.Fatalf("flow cookie not cleared on its path: %v %v", rec.Result().Cookies(), jar)
	}
}

func TestSAMLRefusedSignInKeepsALinkWrittenMeanwhile(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-first", "user@example.com")))
	ctx := context.Background()
	owner, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-first")
	if err != nil || owner == "" {
		t.Fatalf("owner identity = %q %v", owner, err)
	}
	id, flow = h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-wide", "other@example.com")))
	before := h.libraryUsers()
	samlUnlinkRaceHook = func() {
		if _, err := h.db.ExecContext(ctx, `UPDATE theauth_saml_identities SET user_id = ? WHERE name_id = ?`, owner, "nid-wide"); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { samlUnlinkRaceHook = nil })

	// A refused sign-in that planned another user, while the link moves to the owner underneath it.
	h.rt.samlUnlink(ctx, store.SSOConnection{ID: h.connID, LibraryID: h.libID()},
		samlPlan{expectEngine: owner, nameID: "nid-wide"})
	if got, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-wide"); err != nil || got != owner {
		t.Fatalf("concurrent link = %q %v, want it kept for %q", got, err, owner)
	}
	if got := h.libraryUsers(); got < before {
		t.Fatalf("library users = %d, want at least %d", got, before)
	}
}

func TestSAMLRefusedJoinForgetsTheLink(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-join", "join@example.com")))
	ctx := context.Background()
	engine, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-join")
	if err != nil || engine == "" {
		t.Fatalf("identity = %q %v", engine, err)
	}
	legacy, err := h.rt.authEngine.LegacyUserFor(ctx, engine)
	if err != nil || legacy == "" {
		t.Fatalf("legacy = %q %v", legacy, err)
	}
	// A refused sign-in that added the membership undoes it, and the link with it.
	h.rt.samlUnlink(ctx, store.SSOConnection{ID: h.connID, LibraryID: h.libID()},
		samlPlan{expectEngine: engine, legacyID: legacy, nameID: "nid-join", joined: true})
	if got, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-join"); err != nil || got != "" {
		t.Fatalf("link kept without membership = %q %v", got, err)
	}
	// The account still exists, and an identity is never attached to an existing account by email.
	id, flow = h.start()
	wantSAMLError(t, h.post(flow, h.respond(id, "nid-join", "join@example.com")), samlErrEmailInUse)
	h.wantNoIdentity("nid-join")
}
