package api

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/crewjam/saml"
)

// signedAssertion renders a as an element signed with the test IdP key.
func (i *testIDP) signedAssertion(t testing.TB, a *saml.Assertion, o idpOptions) *etree.Element {
	t.Helper()
	md, err := url.Parse(o.Issuer)
	if err != nil {
		t.Fatal(err)
	}
	req := &saml.IdpAuthnRequest{
		IDP:                     &saml.IdentityProvider{Key: i.Key, Certificate: i.Cert, MetadataURL: *md},
		HTTPRequest:             httptest.NewRequest("POST", "https://idp.invalid/sso", nil),
		Request:                 saml.AuthnRequest{ID: o.InResponseTo},
		ServiceProviderMetadata: &saml.EntityDescriptor{},
		SPSSODescriptor:         &saml.SPSSODescriptor{},
		ACSEndpoint:             &saml.IndexedEndpoint{Binding: saml.HTTPPostBinding, Location: o.Destination},
		Assertion:               a,
		Now:                     a.IssueInstant,
	}
	if err := req.MakeAssertionEl(); err != nil {
		t.Fatal(err)
	}
	return req.AssertionEl
}

// respondWith renders an unsigned Response wrapper holding the given children.
func respondWith(t testing.TB, o idpOptions, children ...*etree.Element) string {
	t.Helper()
	resp := &saml.Response{
		Destination: o.Destination, ID: "id-" + idpRandHex(), InResponseTo: o.InResponseTo,
		IssueInstant: time.Now(), Version: "2.0", Issuer: &saml.Issuer{Value: o.Issuer},
		Status: saml.Status{StatusCode: saml.StatusCode{Value: saml.StatusSuccess}},
	}
	root := resp.Element()
	for _, c := range children {
		root.AddChild(c)
	}
	doc := etree.NewDocument()
	doc.SetRoot(root)
	buf, err := doc.WriteToBytes()
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func (h *samlHarness) wantNoIdentity(nameIDs ...string) {
	h.t.Helper()
	for _, n := range nameIDs {
		lib, err := h.rt.authEngine.SAMLIdentityUser(context.Background(), h.libID(), n)
		if err != nil || lib != "" {
			h.t.Fatalf("identity for %q = %q %v, want none", n, lib, err)
		}
	}
}

func (h *samlHarness) libraryUsers() int {
	h.t.Helper()
	var n int
	if err := h.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM theauth_users`).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestSAMLRefusesMoreThanOneAssertion(t *testing.T) {
	h := newSAMLHarness(t, nil)
	ctx := context.Background()
	owner := storeUserWithAbilitiesForTest(t, h.db, "owner@example.com", []string{AbilityRoot})
	if _, err := h.rt.libSessions.SyncUser(ctx, toLibUser(owner)); err != nil {
		t.Fatal(err)
	}
	wrap := func(el *etree.Element) *etree.Element {
		w := etree.NewElement("samlp:Extensions")
		w.AddChild(el)
		return w
	}
	cases := []struct {
		name  string
		build func(o idpOptions, other, answer *saml.Assertion) []*etree.Element
	}{
		{"other first, both signed", func(o idpOptions, other, answer *saml.Assertion) []*etree.Element {
			return []*etree.Element{h.idp.signedAssertion(t, other, o), h.idp.signedAssertion(t, answer, o)}
		}},
		{"other second, both signed", func(o idpOptions, other, answer *saml.Assertion) []*etree.Element {
			return []*etree.Element{h.idp.signedAssertion(t, answer, o), h.idp.signedAssertion(t, other, o)}
		}},
		{"other second, unsigned", func(o idpOptions, other, answer *saml.Assertion) []*etree.Element {
			return []*etree.Element{h.idp.signedAssertion(t, answer, o), other.Element()}
		}},
		{"other nested outside the signature", func(o idpOptions, other, answer *saml.Assertion) []*etree.Element {
			return []*etree.Element{h.idp.signedAssertion(t, answer, o), wrap(other.Element())}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := h.libraryUsers()
			id, flow := h.start()
			tg := h.target(id)
			o := h.idp.DefaultOptions(tg)
			other := h.idp.Assertion(h.target(""), "nid-other", map[string][]string{"email": {"owner@example.com"}}, time.Now())
			answer := h.idp.Assertion(tg, "nid-answer", map[string][]string{"email": {"answer@example.com"}}, time.Now())
			wantSAMLError(t, h.post(flow, respondWith(t, o, c.build(o, other, answer)...)), samlErrInvalid)
			h.wantNoIdentity("nid-other", "nid-answer")
			if _, err := h.db.GetUserByEmail(ctx, "answer@example.com"); err == nil {
				t.Fatal("a refused sign-in left a platform user behind")
			}
			if got := h.libraryUsers(); got != before {
				t.Fatalf("library users = %d, want %d", got, before)
			}
		})
	}

	// The NameID from a refused response is not linked to the root account.
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-other", "later@example.com")))
	lib, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-other")
	if err != nil || lib == "" {
		t.Fatalf("identity = %q %v", lib, err)
	}
	if legacy, _ := h.rt.authEngine.LegacyUserFor(ctx, lib); legacy == "" || legacy == owner.ID {
		t.Fatalf("identity maps to %q", legacy)
	}
}

func TestSAMLSingleSignedAssertionInUnsignedResponseSignsIn(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	tg := h.target(id)
	o := h.idp.DefaultOptions(tg)
	a := h.idp.Assertion(tg, "nid-solo", map[string][]string{"email": {"solo@example.com"}}, time.Now())
	wantSAMLSession(t, h, h.post(flow, respondWith(t, o, h.idp.signedAssertion(t, a, o))))

	// The same shape without a signature on the assertion is refused.
	id, flow = h.start()
	tg = h.target(id)
	o = h.idp.DefaultOptions(tg)
	a = h.idp.Assertion(tg, "nid-bare", map[string][]string{"email": {"bare@example.com"}}, time.Now())
	wantSAMLError(t, h.post(flow, respondWith(t, o, a.Element())), samlErrInvalid)
	h.wantNoIdentity("nid-bare")
}

func TestSAMLLinkedRootAccountIsRefused(t *testing.T) {
	h := newSAMLHarness(t, nil)
	ctx := context.Background()
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-up", "up@example.com")))
	u, err := h.db.GetUserByEmail(ctx, "up@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.UpdateUserAbilities(ctx, u.ID, []string{AbilityRoot}); err != nil {
		t.Fatal(err)
	}
	id, flow = h.start()
	wantSAMLError(t, h.post(flow, h.respond(id, "nid-up", "up@example.com")), samlErrNotProvisioned)
}

func TestSAMLRefusedSignInLeavesNoIdentityRows(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-first", "user@example.com")))
	before := h.libraryUsers()

	// A compatibility form of a known address folds to the same platform account.
	for range 2 {
		id, flow = h.start()
		wantSAMLError(t, h.post(flow, h.respond(id, "nid-wide", "ｕser@example.com")), samlErrEmailInUse)
		h.wantNoIdentity("nid-wide")
		if got := h.libraryUsers(); got != before {
			t.Fatalf("library users = %d, want %d", got, before)
		}
	}
}

func TestSAMLFlowCookieIsScopedAndSingle(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	if !strings.HasPrefix(flow.Name, "__Secure-") || flow.Path != samlPathPrefix+h.connID+"/acs" || flow.Domain != "" {
		t.Fatalf("flow cookie = %+v", flow)
	}
	form := url.Values{"SAMLResponse": {h.respond(id, "nid-two", "two@example.com")}}
	req := httptest.NewRequest(http.MethodPost, samlPathPrefix+h.connID+"/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://idp.example.test")
	req.TLS = &tls.ConnectionState{}
	req.AddCookie(&http.Cookie{Name: flow.Name, Value: "planted"})  //nolint:gosec // request cookie, attributes only apply to Set-Cookie
	req.AddCookie(&http.Cookie{Name: flow.Name, Value: flow.Value}) //nolint:gosec // request cookie, attributes only apply to Set-Cookie
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	wantSAMLError(t, rec, samlErrInvalidState)
}
