package api

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInternalCAEndpoint(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	cookie := loginTestSession(t, rt, db)
	mux := http.NewServeMux()
	rt.registerTLSInternalCARoutes(mux)
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/tls/internal-ca", ""))
		return rec
	}

	if rec := get(); rec.Code != http.StatusNotFound {
		t.Fatalf("without a CA = %d %s, want 404", rec.Code, rec.Body.String())
	}
	// A trailing extra block stands in for anything that must never be echoed back.
	stored := tlsTrustTestPEM(t, true) + "-----BEGIN EXTRA-----\nAAAA\n-----END EXTRA-----\n"
	if err := db.SaveCertStorageValue(context.Background(), internalCARootKey, []byte(stored)); err != nil {
		t.Fatal(err)
	}
	rec := get()
	if rec.Code != http.StatusOK {
		t.Fatalf("with a CA = %d %s", rec.Code, rec.Body.String())
	}
	var out internalCAResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Subject != "CN=Corp Root" || len(out.Fingerprint) != 95 || out.NotAfter.IsZero() || strings.Contains(out.PEM, "EXTRA") {
		t.Fatalf("unexpected response: %+v", out)
	}
}

func TestInternalCADeviceLink(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.secrets = dcFakeKeys{}
	bootstrapTestAdmin(t, db)
	cookie := loginTestSession(t, rt, db)
	mux := http.NewServeMux()
	rt.registerTLSInternalCARoutes(mux)
	authed := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		return rec
	}
	anon := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	save := func(ca string) {
		t.Helper()
		stored := ca + "-----BEGIN EC PRIVATE KEY-----\nAAAA\n-----END EC PRIVATE KEY-----\n"
		if err := db.SaveCertStorageValue(context.Background(), internalCARootKey, []byte(stored)); err != nil {
			t.Fatal(err)
		}
	}

	if rec := authed("/api/v1/tls/internal-ca/link"); rec.Code != http.StatusNotFound {
		t.Fatalf("link without a CA = %d, want 404", rec.Code)
	}
	save(tlsTrustTestPEM(t, true))
	for _, p := range []string{"/api/v1/tls/internal-ca/link", "/api/v1/tls/internal-ca/file?format=cer"} {
		if rec := anon(p); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s = %d, want 401", p, rec.Code)
		}
	}
	if rec := authed("/api/v1/tls/internal-ca/file?format=key"); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown format = %d, want 400", rec.Code)
	}
	var link internalCALinkResponse
	if err := json.Unmarshal(authed("/api/v1/tls/internal-ca/link").Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}

	cer := anon(link.CertificatePath)
	cert, err := x509.ParseCertificate(cer.Body.Bytes())
	if cer.Code != http.StatusOK || err != nil || cert.Subject.CommonName != "Corp Root" {
		t.Fatalf("certificate = %d, %v", cer.Code, err)
	}
	profile := anon(link.ProfilePath)
	if ct := profile.Header().Get("Content-Type"); profile.Code != http.StatusOK || ct != "application/x-apple-aspen-config" {
		t.Fatalf("profile = %d %s", profile.Code, ct)
	}
	body := profile.Body.String()
	if !strings.Contains(body, base64.StdEncoding.EncodeToString(cert.Raw)) || strings.Contains(body, "PRIVATE") {
		t.Fatalf("profile must hold the certificate and nothing else: %s", body)
	}
	if again := authed("/api/v1/tls/internal-ca/file?format=mobileconfig"); again.Body.String() != body {
		t.Error("the profile must be stable, so a second install replaces the first")
	}

	if rec := anon(strings.Replace(link.CertificatePath, internalCACerFile, "root.key", 1)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown file = %d, want 404", rec.Code)
	}
	if rec := anon(internalCALinkPrefix + "9999999999.AAAA/" + internalCACerFile); rec.Code != http.StatusNotFound {
		t.Errorf("forged link = %d, want 404", rec.Code)
	}
	save(tlsTrustTestPEM(t, true))
	if rec := anon(link.CertificatePath); rec.Code != http.StatusNotFound {
		t.Errorf("link after the CA was replaced = %d, want 404", rec.Code)
	}
	rt.secrets = nil
	if rec := authed("/api/v1/tls/internal-ca/link"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("link without a key = %d, want 503", rec.Code)
	}
}

func TestInternalCALinkExpiry(t *testing.T) {
	key, now := []byte("k"), time.Unix(1000, 0)
	token := signInternalCALink(key, "AA", 1060)
	for name, tc := range map[string]struct {
		key         []byte
		fingerprint string
		token       string
		at          time.Time
		want        bool
	}{
		"valid":         {key, "AA", token, now, true},
		"expired":       {key, "AA", token, time.Unix(1060, 0), false},
		"later expiry":  {key, "AA", strings.Replace(token, "1060", "9060", 1), now, false},
		"other root":    {key, "BB", token, now, false},
		"other key":     {[]byte("x"), "AA", token, now, false},
		"no key loaded": {nil, "AA", signInternalCALink(nil, "AA", 1060), now, false},
		"empty":         {key, "AA", "", now, false},
	} {
		if got := validInternalCALink(tc.key, tc.fingerprint, tc.token, tc.at); got != tc.want {
			t.Errorf("%s = %v, want %v", name, got, tc.want)
		}
	}
}

func TestInternalCAProfileEscapesBrand(t *testing.T) {
	out, err := renderInternalCAProfile(`A & <B>`, internalCAResponse{Fingerprint: strings.Repeat("AB:", 31) + "AB"}, []byte("der"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "A &amp; &lt;B&gt; internal CA") {
		t.Errorf("brand not escaped: %s", out)
	}
	if strings.Contains(string(out), "SHA-256") || strings.Contains(string(out), "AB:AB") {
		t.Errorf("the profile must not vouch for its own fingerprint: %s", out)
	}
}
