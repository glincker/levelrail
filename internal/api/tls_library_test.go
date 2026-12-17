package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// genLibraryPair issues a self-signed server certificate for names, generated per test.
func genLibraryPair(t *testing.T, names []string, notBefore, notAfter time.Time) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: names[0]},
		DNSNames: names, NotBefore: notBefore, NotAfter: notAfter, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
}

func libraryBody(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTLSLibraryAPI(t *testing.T) {
	secrets := newFakeDomainTLSCertSecrets()
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	keyMarker := strings.Split(keyPEM, "\n")[1][:40]

	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if strings.Contains(rec.Body.String(), keyMarker) || strings.Contains(rec.Body.String(), "PRIVATE KEY") {
			t.Fatalf("%s %s response carries key material", method, path)
		}
		return rec
	}

	t.Run("non root is refused", func(t *testing.T) {
		token := seedMatrixToken(t, db, "lib-writer", []string{AbilityWrite})
		for _, p := range []string{"/api/v1/tls/library", "/api/v1/tls/library/coverage"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("GET %s with write token = %d, want 403", p, rec.Code)
			}
		}
	})

	t.Run("dry run writes nothing", func(t *testing.T) {
		rec := do(http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM, "dry_run": true}))
		if rec.Code != http.StatusOK {
			t.Fatalf("dry run = %d %s", rec.Code, rec.Body.String())
		}
		var got tlsLibraryValidationResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if !got.Valid || !got.DryRun || strings.Join(got.Impact.NewlyCovered, ",") != "app.example.com" {
			t.Fatalf("dry run report = %+v", got)
		}
		if len(secrets.values) != 0 {
			t.Fatalf("dry run stored secrets: %d", len(secrets.values))
		}
		if list, _ := db.ListTLSLibraryCerts(context.Background()); len(list) != 0 {
			t.Fatalf("dry run stored rows: %+v", list)
		}
	})

	t.Run("invalid pair is rejected with a report", func(t *testing.T) {
		_, otherKey := genLibraryPair(t, []string{"x.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
		rec := do(http.MethodPost, "/api/v1/tls/library/validate", libraryBody(t, map[string]any{"cert": certPEM, "key": otherKey}))
		var got tlsLibraryValidationResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusOK || got.Valid || got.Report.KeyMatches {
			t.Fatalf("validate = %d %+v", rec.Code, got)
		}
	})

	var id string
	t.Run("add, replace, versions, rollback, renew refused, remove", func(t *testing.T) {
		rec := do(http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"name": "corp", "cert": certPEM, "key": keyPEM}))
		if rec.Code != http.StatusCreated {
			t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
		}
		var c tlsLibraryCertResource
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		id = c.ID
		if c.ActiveVersion != 1 || strings.Join(c.ServedHosts, ",") != "app.example.com" {
			t.Fatalf("added = %+v", c)
		}
		stored := false
		for k, v := range secrets.values {
			if strings.HasPrefix(k, store.TLSLibrarySecretsPrefix(id)+"v1-") && strings.HasSuffix(k, "/"+store.DomainTLSCertPrivateKeyEnvKey) && v == keyPEM {
				stored = true
			}
		}
		if !stored {
			t.Fatal("key not stored through secrets under a suffixed version service")
		}

		rec = do(http.MethodPost, "/api/v1/apps/web/domains/app.example.com/cert/renew", "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("renew of a covered host = %d, want 409", rec.Code)
		}

		cert2, key2 := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(1, 0, 0))
		rec = do(http.MethodPut, "/api/v1/tls/library/"+id, libraryBody(t, map[string]any{"cert": cert2, "key": key2}))
		if rec.Code != http.StatusOK {
			t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
		}
		rec = do(http.MethodGet, "/api/v1/tls/library/"+id+"/versions", "")
		var vs tlsLibraryVersionsResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &vs)
		if len(vs.Versions) != 2 || !vs.Versions[0].Active || vs.Versions[0].Version != 2 {
			t.Fatalf("versions = %+v", vs)
		}
		rec = do(http.MethodPost, "/api/v1/tls/library/"+id+"/rollback", `{"version":1}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
		}

		// An expired kept version is refused.
		if err := db.AddTLSLibraryVersion(context.Background(), store.TLSLibraryVersion{CertID: id, Version: 3, SANs: []string{"*.example.com"},
			NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.AddDate(0, 0, -1), Fingerprint: "old", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		rec = do(http.MethodPost, "/api/v1/tls/library/"+id+"/rollback", `{"version":3}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("rollback to an expired version = %d, want 409", rec.Code)
		}

		for _, p := range []string{"/api/v1/tls/library", "/api/v1/tls/library/" + id, "/api/v1/tls/library/coverage"} {
			if rec := do(http.MethodGet, p, ""); rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d", p, rec.Code)
			}
		}
		if rec := do(http.MethodDelete, "/api/v1/tls/library/"+id, ""); rec.Code != http.StatusNoContent {
			t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
		}
		for k := range secrets.values {
			if strings.HasPrefix(k, "tls-library/"+id) {
				t.Fatalf("secret left after delete: %s", k)
			}
		}
	})
}

func TestTLSLibraryDeleteErasesKeysFirstAndSweepsOrphans(t *testing.T) {
	db := openTestDB(t)
	seedAppWithDomain(t, db)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithDomainTLSCertSecrets(mgr))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	rec := do(http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	prefix := store.TLSLibrarySecretsPrefix(c.ID)
	orphan := prefix + "v9-orphan"
	if err := mgr.SetValue(ctx, orphan, store.DomainTLSCertPrivateKeyEnvKey, "orphan"); err != nil {
		t.Fatal(err)
	}
	if rec := do(http.MethodDelete, "/api/v1/tls/library/"+c.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if left, _ := db.ListSecretServicesWithPrefix(ctx, prefix); len(left) != 0 {
		t.Fatalf("keys left after delete: %v", left)
	}
	// With the row already gone, a removal still sweeps keys under the id.
	if err := mgr.SetValue(ctx, orphan, store.DomainTLSCertPrivateKeyEnvKey, "orphan"); err != nil {
		t.Fatal(err)
	}
	if rec := do(http.MethodDelete, "/api/v1/tls/library/"+c.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("sweep delete = %d %s", rec.Code, rec.Body.String())
	}
	if left, _ := db.ListSecretServicesWithPrefix(ctx, prefix); len(left) != 0 {
		t.Fatalf("orphan left after sweep: %v", left)
	}
	if rec := do(http.MethodDelete, "/api/v1/tls/library/"+c.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete of nothing = %d, want 404", rec.Code)
	}
}

func TestTLSLibraryRefusedUploadIsAuditedWithItsStatus(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, _ := genLibraryPair(t, []string{"a.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	_, otherKey := genLibraryPair(t, []string{"b.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": otherKey})))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mismatched pair = %d, want 400", rec.Code)
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == auditActionTLSLibraryAdd {
			if e.StatusCode != http.StatusBadRequest || strings.Contains(e.Detail, "PRIVATE KEY") {
				t.Fatalf("audit entry = status %d detail %s", e.StatusCode, e.Detail)
			}
			return
		}
	}
	t.Fatal("refused upload was not audited")
}
