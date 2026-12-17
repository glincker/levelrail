package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/store"
)

// resolvingTLSSecrets lets the export read back what the fake stored.
type resolvingTLSSecrets struct{ *fakeDomainTLSCertSecrets }

func (r resolvingTLSSecrets) Resolve(_ context.Context, svc, envKey string) (string, error) {
	return r.values[svc+"/"+envKey], nil
}

type tlsExportFixture struct {
	rt      *Router
	db      *store.DB
	mux     *http.ServeMux
	cookie  *http.Cookie
	libID   string
	cert    string
	key     string
	keyBody string
}

func newTLSExportFixture(t *testing.T) *tlsExportFixture {
	t.Helper()
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, resolvingTLSSecrets{newFakeDomainTLSCertSecrets()})
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	cert, key := genLibraryPair(t, []string{"app.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": cert, "key": key}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	mux := http.NewServeMux()
	rt.registerTLSExportRoutes(mux)
	return &tlsExportFixture{rt: rt, db: db, mux: mux, cookie: cookie, libID: c.ID, cert: cert, key: key}
}

func (f *tlsExportFixture) post(t *testing.T, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodPost, "/api/v1/tls/export", libraryBody(t, body)))
	return rec
}

func (f *tlsExportFixture) libSource() map[string]any {
	return map[string]any{"kind": "library", "id": f.libID}
}

func TestTLSExportPEMBundleRoundTrip(t *testing.T) {
	f := newTLSExportFixture(t)
	rec := f.post(t, map[string]any{"source": f.libSource(), "format": "pem-bundle"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "fullchain.pem") {
		t.Fatalf("cert only = %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatal("certificate only export carries a key")
	}

	rec = f.post(t, map[string]any{"source": f.libSource(), "format": "pem-bundle", "include_key": true, "confirm_private_key": true})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("with key = %d %v", rec.Code, rec.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		files[zf.Name] = string(b)
	}
	if _, err := tls.X509KeyPair([]byte(files["fullchain.pem"]), []byte(files["privkey.pem"])); err != nil {
		t.Fatalf("round trip pair: %v", err)
	}
}

func TestTLSExportK8sSecretRoundTrip(t *testing.T) {
	f := newTLSExportFixture(t)
	rec := f.post(t, map[string]any{"source": f.libSource(), "format": "k8s-secret", "include_key": true, "confirm_private_key": true, "name": "site-tls", "namespace": "web"})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/yaml" {
		t.Fatalf("k8s = %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	var doc k8sSecretDoc
	if err := yaml.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Type != "kubernetes.io/tls" || doc.Kind != "Secret" || doc.Metadata.Name != "site-tls" || doc.Metadata.Namespace != "web" {
		t.Fatalf("unexpected secret: %+v", doc)
	}
	crt, _ := base64.StdEncoding.DecodeString(doc.Data["tls.crt"])
	key, _ := base64.StdEncoding.DecodeString(doc.Data["tls.key"])
	if _, err := tls.X509KeyPair(crt, key); err != nil {
		t.Fatalf("round trip pair: %v", err)
	}

	rec = f.post(t, map[string]any{"source": f.libSource(), "format": "k8s-secret", "namespace": "Bad_NS"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad namespace = %d", rec.Code)
	}
}

func TestTLSExportKeyNeedsConfirmAndIsAuditedWithoutKey(t *testing.T) {
	f := newTLSExportFixture(t)
	rec := f.post(t, map[string]any{"source": f.libSource(), "format": "pem-bundle", "include_key": true})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeTLSExportConfirm) {
		t.Fatalf("no confirm = %d %s", rec.Code, rec.Body.String())
	}
	if rec = f.post(t, map[string]any{"source": f.libSource(), "format": "pem-bundle", "include_key": true, "confirm_private_key": true}); rec.Code != http.StatusOK {
		t.Fatalf("key export = %d %s", rec.Code, rec.Body.String())
	}
	entries, err := f.db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Action != auditActionTLSExport || !strings.Contains(e.Detail, `"outcome":"ok"`) {
			continue
		}
		found = true
		if strings.Contains(e.Detail, "PRIVATE KEY") || strings.Contains(e.Detail, "BEGIN") ||
			!strings.Contains(e.Detail, `"format":"pem-bundle"`) || !strings.Contains(e.Detail, `"include_key":"true"`) {
			t.Fatalf("audit detail = %s", e.Detail)
		}
	}
	if !found {
		t.Fatal("no tls_export audit row")
	}
}

func TestTLSExportKeyRateLimit(t *testing.T) {
	f := newTLSExportFixture(t)
	f.rt.tlsExportLimiter().source = func() int { return 1 }
	body := map[string]any{"source": f.libSource(), "format": "pem-bundle", "include_key": true, "confirm_private_key": true}
	if rec := f.post(t, body); rec.Code != http.StatusOK {
		t.Fatalf("first = %d", rec.Code)
	}
	if rec := f.post(t, body); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second = %d, want 429", rec.Code)
	}
}

func TestTLSExportDomainAndACMESources(t *testing.T) {
	f := newTLSExportFixture(t)
	now := time.Now()
	cert, key := genLibraryPair(t, []string{"custom.example.com"}, now.Add(-time.Hour), now.AddDate(0, 3, 0))
	if err := f.db.SaveCertStorageValue(context.Background(), "certificates/acme-v02/x/custom.example.com/custom.example.com.crt", []byte(cert)); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveCertStorageValue(context.Background(), "certificates/acme-v02/x/custom.example.com/custom.example.com.key", []byte(key)); err != nil {
		t.Fatal(err)
	}
	rec := f.post(t, map[string]any{"source": map[string]any{"kind": "acme", "host": "custom.example.com"}, "format": "pem-bundle", "include_key": true, "confirm_private_key": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("acme = %d %s", rec.Code, rec.Body.String())
	}
	if rec = f.post(t, map[string]any{"source": map[string]any{"kind": "acme", "host": "missing.example.com"}, "format": "pem-bundle"}); rec.Code != http.StatusNotFound {
		t.Fatalf("missing acme = %d", rec.Code)
	}

	dcert, dkey := genLibraryPair(t, []string{"app.example.com"}, now.Add(-time.Hour), now.AddDate(0, 3, 0))
	put := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(put, authedRequest(t, f.cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/tls-cert", libraryBody(t, map[string]any{"cert": dcert, "key": dkey})))
	if put.Code != http.StatusOK {
		t.Fatalf("set custom = %d %s", put.Code, put.Body.String())
	}
	src := map[string]any{"kind": "domain", "app": "web", "host": "app.example.com"}
	if rec = f.post(t, map[string]any{"source": src, "format": "k8s-secret", "include_key": true, "confirm_private_key": true}); rec.Code != http.StatusOK {
		t.Fatalf("domain = %d %s", rec.Code, rec.Body.String())
	}
	src["app"] = "other"
	if rec = f.post(t, map[string]any{"source": src, "format": "pem-bundle"}); rec.Code != http.StatusNotFound {
		t.Fatalf("wrong app = %d", rec.Code)
	}
}

func TestTLSExportHonoursPerAppDeny(t *testing.T) {
	f := newTLSExportFixture(t)
	now := time.Now()
	cert, key := genLibraryPair(t, []string{"app.example.com"}, now.Add(-time.Hour), now.AddDate(0, 3, 0))
	ctx := context.Background()
	for k, v := range map[string]string{
		"certificates/acme-v02/x/app.example.com/app.example.com.crt": cert,
		"certificates/acme-v02/x/app.example.com/app.example.com.key": key,
	} {
		if err := f.db.SaveCertStorageValue(ctx, k, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"source": map[string]any{"kind": "acme", "host": "app.example.com"}, "format": "pem-bundle"}
	if rec := f.post(t, body); rec.Code != http.StatusOK {
		t.Fatalf("before deny = %d %s", rec.Code, rec.Body.String())
	}
	_, uid, _, known := f.rt.currentActor(authedRequest(t, f.cookie, http.MethodGet, "/", ""))
	if !known {
		t.Fatal("no actor")
	}
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_deny_web", Name: "deny-web", Document: `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_deny_web", "pol_deny_web", store.PrincipalTypeUser, uid); err != nil {
		t.Fatal(err)
	}
	if rec := f.post(t, body); rec.Code != http.StatusNotFound {
		t.Fatalf("after deny = %d %s", rec.Code, rec.Body.String())
	}
	body["source"] = map[string]any{"kind": "domain", "app": "web", "host": "app.example.com"}
	if rec := f.post(t, body); rec.Code != http.StatusNotFound {
		t.Fatalf("domain after deny = %d", rec.Code)
	}
}

func TestTLSExportPKCS12RoundTrip(t *testing.T) {
	f := newTLSExportFixture(t)
	const pw = "s3cret-pass"
	for _, tc := range []struct {
		format, ext string
		legacy      bool
	}{{"pfx", ".pfx", false}, {"jks", ".p12", false}, {"pfx", ".pfx", true}} {
		rec := f.post(t, map[string]any{"source": f.libSource(), "format": tc.format, "include_key": true, "confirm_private_key": true, "password": pw, "legacy": tc.legacy})
		if rec.Code != http.StatusOK || !strings.HasSuffix(rec.Header().Get("Content-Disposition"), tc.ext+`"`) {
			t.Fatalf("%s = %d %v %s", tc.format, rec.Code, rec.Header(), rec.Body.String())
		}
		key, leaf, _, err := pkcs12.DecodeChain(rec.Body.Bytes(), pw)
		if err != nil {
			t.Fatalf("decode %s: %v", tc.format, err)
		}
		want, _ := tls.X509KeyPair([]byte(f.cert), []byte(f.key))
		if leaf == nil || !bytes.Equal(leaf.Raw, want.Certificate[0]) || key == nil {
			t.Fatalf("%s round trip mismatch", tc.format)
		}
		if _, _, _, err := pkcs12.DecodeChain(rec.Body.Bytes(), "wrong-password"); err == nil {
			t.Fatal("wrong password decoded")
		}
	}
}

func TestTLSExportPKCS12RulesAndAuditHasNoPassword(t *testing.T) {
	f := newTLSExportFixture(t)
	base := map[string]any{"source": f.libSource(), "format": "pfx", "include_key": true, "confirm_private_key": true}
	short := map[string]any{"password": "short"}
	for k, v := range base {
		short[k] = v
	}
	if rec := f.post(t, short); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeTLSExportPassword) {
		t.Fatalf("short password = %d %s", rec.Code, rec.Body.String())
	}
	nokey := map[string]any{"source": f.libSource(), "format": "jks", "password": "longenough1"}
	if rec := f.post(t, nokey); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeTLSExportKeyNeeded) {
		t.Fatalf("no key = %d %s", rec.Code, rec.Body.String())
	}
	base["password"] = "audit-pass-123"
	if rec := f.post(t, base); rec.Code != http.StatusOK {
		t.Fatalf("export = %d", rec.Code)
	}
	entries, err := f.db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Detail, "audit-pass-123") || strings.Contains(e.Detail, "short") {
			t.Fatalf("audit holds a password: %s", e.Detail)
		}
	}
}
