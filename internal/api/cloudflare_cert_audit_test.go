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
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// certsWriteFake is a Cloudflare that signs the CSR it is given, so the issue route can run end to end.
func certsWriteFake(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		switch {
		case r.URL.Path == "/zones/"+testZone:
			ok(`{"id":"` + testZone + `","name":"example.com"}`)
		case r.URL.Path == "/zones/"+testZone+"/settings":
			ok(`[{"id":"ssl","value":"full"}]`)
		case r.URL.Path == "/zones/"+testZone+"/settings/ssl" || r.Method == http.MethodDelete:
			ok(`{}`)
		case r.URL.Path == "/certificates" && r.Method == http.MethodPost:
			var body struct {
				CSR string `json:"csr"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			blk, _ := pem.Decode([]byte(body.CSR))
			csr, err := x509.ParseCertificateRequest(blk.Bytes)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "app.example.com"}, DNSNames: csr.DNSNames,
				NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(30 * 24 * time.Hour)}
			// Self-signed with the CSR key: only the public half is known here, so a throwaway CA key signs.
			der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, csr.PublicKey, testCAKey(t))
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
			b, _ := json.Marshal(map[string]any{"id": "cf-new", "hostnames": csr.DNSNames, "request_type": "origin-ecc",
				"expires_on": tmpl.NotAfter.Format("2006-01-02 15:04:05 +0000 UTC"), "certificate": certPEM})
			ok(string(b))
		default:
			ok(`[]`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func cfAuditRow(t *testing.T, db *store.DB, action string) store.AuditEntry {
	t.Helper()
	rows, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.Action == action {
			return e
		}
	}
	t.Fatalf("no audit row with action %q among %d rows", action, len(rows))
	return store.AuditEntry{}
}

// Cert writes must leave one audit row naming the target, and never any key material.
func TestCloudflareCertWritesRecordAuditRows(t *testing.T) {
	certsWriteFake(t)
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	seedAppWithDomain(t, db)
	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())

	issue := `{"zone_id":"` + testZone + `","hosts":["app.example.com"],"validity_days":30,"key_type":"ecc","install":{"app":"web","domain":"app.example.com"}}`
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/certificates/origin", issue)
	if rec.Code != http.StatusCreated {
		t.Fatalf("issue = %d %s", rec.Code, rec.Body)
	}
	var issued cloudflareIssueResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatal(err)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/zones/"+testZone+"/ssl-mode", `{"mode":"strict"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ssl mode = %d %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/cloudflare/certificates/origin/"+issued.Certificate.ID+"?force=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body)
	}

	for action, target := range map[string]string{
		"cloudflare.cert.issue":   issued.Certificate.ID,
		"cloudflare.ssl_mode.set": testZone,
		"cloudflare.cert.revoke":  issued.Certificate.ID,
	} {
		e := cfAuditRow(t, db, action)
		if !strings.Contains(e.Detail, target) || e.ActorID != userID {
			t.Fatalf("%s row = actor %q detail %s, want target %s", action, e.ActorID, e.Detail, target)
		}
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), "PRIVATE KEY") || strings.Contains(string(raw), "BEGIN") {
			t.Fatalf("%s row carries key material: %s", action, raw)
		}
	}
}

// A dry run is a plan, so it must not write an audit row.
func TestCloudflareCertDryRunWritesNoAuditRow(t *testing.T) {
	certsWriteFake(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/zones/"+testZone+"/ssl-mode", `{"mode":"full","dry_run":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	rows, _ := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	for _, e := range rows {
		if strings.HasPrefix(e.Action, "cloudflare.ssl_mode") {
			t.Fatalf("dry run wrote %q", e.Action)
		}
	}
}

func testCAKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
