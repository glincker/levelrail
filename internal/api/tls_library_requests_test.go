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
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type resolvingTLSCertSecrets struct{ *fakeDomainTLSCertSecrets }

func (f resolvingTLSCertSecrets) Resolve(_ context.Context, svc, key string) (string, error) {
	v, ok := f.values[svc+"/"+key]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

// signTLSRequestCSR issues a server certificate over the CSR from a throwaway test CA.
func signTLSRequestCSR(t *testing.T, csrPEM string) (string, string) {
	t.Helper()
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil {
		t.Fatal("no CSR PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("bad CSR: %v", err)
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Corp CA"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.AddDate(1, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: csr.Subject, DNSNames: csr.DNSNames, NotBefore: now.Add(-time.Hour),
		NotAfter: now.AddDate(0, 6, 0), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, csr.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	enc := func(b []byte) string { return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b})) }
	return enc(der), enc(caDER)
}

func TestTLSLibraryRequestAPI(t *testing.T) {
	secrets := resolvingTLSCertSecrets{newFakeDomainTLSCertSecrets()}
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	// Both route sets on one mux also proves their patterns do not conflict.
	mux := http.NewServeMux()
	rt.registerTLSLibraryRoutes(mux)
	rt.registerTLSLibraryRequestRoutes(mux)
	var bodies strings.Builder
	do := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		bodies.WriteString(rec.Body.String())
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	const base = "/api/v1/tls/library-requests"
	create := func(body string) (tlsLibraryRequestResource, string) {
		t.Helper()
		var req tlsLibraryRequestResource
		_ = json.Unmarshal(do(http.MethodPost, base, body, http.StatusCreated).Body.Bytes(), &req)
		for k, v := range secrets.values {
			if strings.HasSuffix(k, "/"+store.DomainTLSCertPrivateKeyEnvKey) {
				stored, _, _ := db.GetTLSLibraryRequest(context.Background(), req.ID)
				if k == stored.SecretRef+"/"+store.DomainTLSCertPrivateKeyEnvKey {
					return req, v
				}
			}
		}
		t.Fatal("no stored key for the request")
		return req, ""
	}

	do(http.MethodPost, base, `{"sans":["*"]}`, http.StatusBadRequest)
	do(http.MethodPost, base, `{"sans":["10.0.0.1"]}`, http.StatusBadRequest)
	req, key := create(`{"sans":["*.Example.com","example.com"],"organization":"Corp"}`)
	if req.Status != store.TLSLibraryRequestPending || req.KeyAlgorithm != tlsKeyECDSAP256 || req.SANs[0] != "*.example.com" {
		t.Fatalf("created = %+v", req)
	}
	do(http.MethodGet, base, "", http.StatusOK)
	do(http.MethodGet, base+"/"+req.ID, "", http.StatusOK)
	if csr := do(http.MethodGet, base+"/"+req.ID+"/csr", "", http.StatusOK).Body.String(); csr != req.CSRPEM {
		t.Fatal("csr download differs")
	}

	other, otherKey := create(`{"sans":["other.example.com"],"key_algorithm":"rsa2048"}`)
	wrongCert, _ := signTLSRequestCSR(t, other.CSRPEM)
	do(http.MethodPost, base+"/"+req.ID+"/complete", libraryBody(t, map[string]any{"cert": wrongCert}), http.StatusBadRequest)

	cert, chain := signTLSRequestCSR(t, req.CSRPEM)
	rec := do(http.MethodPost, base+"/"+req.ID+"/complete", libraryBody(t, map[string]any{"cert": cert, "chain": chain}), http.StatusCreated)
	var lib tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &lib)
	if lib.ID == "" || strings.Join(lib.ServedHosts, ",") != "app.example.com" {
		t.Fatalf("library cert = %+v", lib)
	}
	do(http.MethodPost, base+"/"+req.ID+"/complete", libraryBody(t, map[string]any{"cert": cert}), http.StatusConflict)
	do(http.MethodDelete, base+"/"+req.ID, "", http.StatusConflict)
	stored, _, _ := db.GetTLSLibraryRequest(context.Background(), req.ID)
	if !strings.HasPrefix(stored.SecretRef, store.TLSLibrarySecretsPrefix(lib.ID)) || secrets.values[stored.SecretRef+"/"+store.DomainTLSCertPrivateKeyEnvKey] != key {
		t.Fatal("completed certificate does not keep the request key")
	}

	secrets.err = errors.New("erase down")
	do(http.MethodDelete, base+"/"+other.ID, "", http.StatusInternalServerError)
	secrets.err = nil
	do(http.MethodDelete, base+"/"+other.ID, "", http.StatusNoContent)
	cancelled, _, _ := db.GetTLSLibraryRequest(context.Background(), other.ID)
	if _, ok := secrets.values[cancelled.SecretRef+"/"+store.DomainTLSCertPrivateKeyEnvKey]; ok || cancelled.Status != store.TLSLibraryRequestCancelled {
		t.Fatalf("cancel kept the key or status = %s", cancelled.Status)
	}
	do(http.MethodPost, base+"/"+other.ID+"/complete", libraryBody(t, map[string]any{"cert": wrongCert}), http.StatusConflict)

	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil || len(entries) == 0 {
		t.Fatalf("audit entries = %d, err = %v", len(entries), err)
	}
	for _, e := range entries {
		bodies.WriteString(e.Detail)
	}
	for _, k := range []string{key, otherKey} {
		if strings.Contains(bodies.String(), strings.Split(k, "\n")[1][:40]) {
			t.Fatal("key material in a response or audit detail")
		}
	}
	if strings.Contains(bodies.String(), "PRIVATE KEY") {
		t.Fatal("key material in a response or audit detail")
	}
}

func TestTLSLibraryRequestInputLimits(t *testing.T) {
	names := make([]string, maxTLSRequestSANs+1)
	for i := range names {
		names[i] = fmt.Sprintf("h%d.example.com", i)
	}
	if _, err := tlsRequestNames(names); err == nil {
		t.Fatal("too many names accepted")
	}
	if got, err := tlsRequestNames(names[:maxTLSRequestSANs]); err != nil || len(got) != maxTLSRequestSANs {
		t.Fatalf("limit refused: %d %v", len(got), err)
	}
	long := strings.Repeat("\u00e9", maxTLSRequestName+5)
	if got, err := tlsRequestText("name", long, maxTLSRequestName); err != nil || got != strings.Repeat("\u00e9", maxTLSRequestName) {
		t.Fatalf("cut split a rune or missed the limit: %q %v", got, err)
	}
	if _, err := tlsRequestSubjectField("organization", "a\nb"); err == nil {
		t.Fatal("control character accepted")
	}
}
