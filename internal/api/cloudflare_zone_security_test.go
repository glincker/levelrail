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
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type securityFake struct {
	mu      sync.Mutex
	patches []string
	// recordReads counts reads of the zone's DNS records.
	recordReads int
}

func seedPublicCert(t *testing.T, db *store.DB, domain string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour)}
	parent := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "YE1", Organization: []string{"Let's Encrypt"}}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveCertStorageValue(t.Context(), "certificates/acme/"+domain+"/"+domain+".crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		t.Fatal(err)
	}
}

func (f *securityFake) install(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/"+testZone+"/settings":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"},{"id":"always_use_https","value":"on"},{"id":"min_tls_version","value":"1.2"},{"id":"security_header","value":{"strict_transport_security":{"enabled":true,"max_age":31536000,"include_subdomains":true,"preload":false}}}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			result := "[]"
			if r.URL.Query().Get("name") == "example.com" {
				result = `[{"id":"` + testZone + `","name":"example.com"}]`
			}
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		case r.Method == http.MethodGet && r.URL.Path == "/zones/"+testZone+"/dns_records":
			f.recordReads++
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"r1","type":"A","name":"www.example.com","content":"1.1.1.1","proxied":true},{"id":"r2","type":"A","name":"direct.example.com","content":"1.1.1.1","proxied":false}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/certificates":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/settings/"):
			f.patches = append(f.patches, r.URL.Path)
			_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":7003,"message":"not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func (f *securityFake) patchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.patches)
}

func TestCloudflareZoneSecurity(t *testing.T) {
	f := &securityFake{}
	f.install(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	admin := loginTestSession(t, rt, db)
	path := cacheBase + "/security"

	var got struct {
		SSL    string `json:"ssl"`
		HTTPS  bool   `json:"always_https"`
		MinTLS string `json:"min_tls"`
		HSTS   struct {
			MaxAge int `json:"max_age"`
		} `json:"hsts"`
		Sources map[string]string `json:"sources"`
	}
	rec := doPolicy(t, rt, admin, http.MethodGet, path, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.SSL != "full" || !got.HTTPS || got.MinTLS != "1.2" || got.HSTS.MaxAge != 31536000 || got.Sources["cloudflare"] != "ok" {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}

	weaken := `{"ssl":"flexible","min_tls":"1.3","hsts":{"max_age":15552000,"preload":true},"dry_run":true}`
	rec = doPolicy(t, rt, admin, http.MethodPut, path, weaken)
	var plan struct {
		Diff []struct {
			Field   string `json:"field"`
			Weakens bool   `json:"weakens"`
		} `json:"diff"`
		Critical bool `json:"critical"`
		StepUp   struct {
			Required bool `json:"required"`
		} `json:"step_up"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK || !plan.Critical || !plan.StepUp.Required {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	want := map[string]bool{"ssl": true, "min_tls": false, "hsts.max_age": true, "hsts.preload": false}
	if len(plan.Diff) != len(want) {
		t.Fatalf("diff = %s", rec.Body)
	}
	for _, d := range plan.Diff {
		if w, ok := want[d.Field]; !ok || w != d.Weakens {
			t.Fatalf("diff row %s weakens=%v in %s", d.Field, d.Weakens, rec.Body)
		}
	}

	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"ssl":"flexible"}`); rec.Code == http.StatusOK || f.patchCount() != 0 {
		t.Fatalf("critical apply without step-up = %d, patches %d", rec.Code, f.patchCount())
	}

	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"min_tls":"1.3"}`); rec.Code != http.StatusOK || f.patchCount() != 1 {
		t.Fatalf("safe apply = %d %s patches %d", rec.Code, rec.Body, f.patchCount())
	}

	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"ssl":"strict"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "origin_not_ready") || !strings.Contains(rec.Body.String(), "www.example.com") {
		t.Fatalf("strict without a certificate = %d %s", rec.Code, rec.Body)
	}
	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"ssl":"strict","force":true}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), hubStepUpRequiredCode) {
		t.Fatalf("forced strict without step-up = %d %s", rec.Code, rec.Body)
	}
	seedPublicCert(t, db, "www.example.com")
	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"ssl":"strict"}`); rec.Code != http.StatusForbidden || f.patchCount() != 1 {
		t.Fatalf("covered strict without step-up = %d %s patches %d", rec.Code, rec.Body, f.patchCount())
	}
	grantStepUp(t, rt, admin)
	if rec = doPolicy(t, rt, admin, http.MethodPut, path, `{"ssl":"strict"}`); rec.Code != http.StatusOK || f.patchCount() != 2 {
		t.Fatalf("covered strict = %d %s patches %d", rec.Code, rec.Body, f.patchCount())
	}

	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_sec", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "zone:" + testZone,
		Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	member := sessionCookieForTest(t, rt, "member")
	if rec = doPolicy(t, rt, member, http.MethodPut, path, `{"ssl":"full","dry_run":true}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "missing_grant") {
		t.Fatalf("denied zone = %d %s", rec.Code, rec.Body)
	}
}
