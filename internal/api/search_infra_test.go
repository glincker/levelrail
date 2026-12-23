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
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSearch_InfraKindsRespectCallerScope(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		svc := store.DesiredService{
			Name: app, Image: "nginx:1", Port: 80,
			Env:     map[string]string{"ZEBRA_TOKEN": "s3cretvalue"},
			Volumes: []store.ServiceVolume{{Name: "zebra-data", ContainerPath: "/data"}},
		}
		if err := f.db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.PutExternalApp(ctx, store.ExternalApp{Name: "zebra-external", ContainerName: "zebra"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveTailscaleServe(ctx, store.TailscaleServe{App: appB, Port: 443}); err != nil {
		t.Fatal(err)
	}
	search := func(c *http.Cookie, q string) []string {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, c, http.MethodGet, "/api/v1/search?limit=100&q="+q, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q = %d %s", q, rec.Code, rec.Body.String())
		}
		var out searchResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.refs()
	}
	for _, role := range allTeamRoles {
		for _, q := range []string{"zebra", "tailscale"} {
			for _, ref := range search(f.cookies[role], q) {
				if strings.Contains(ref, appB) || strings.HasPrefix(ref, "external-app:") || strings.HasPrefix(ref, "tailscale:") {
					t.Errorf("%s searching %q saw %q", role, q, ref)
				}
			}
		}
		// Fuzzy matching returns catalog hits, so only tenant records prove a value was indexed.
		for _, ref := range search(f.cookies[role], "s3cretvalue") {
			if !strings.HasPrefix(ref, "template:") && !strings.HasPrefix(ref, "doc:") {
				t.Errorf("%s: env value matched %q", role, ref)
			}
		}
	}
	own := strings.Join(search(f.cookies[store.TeamRoleViewer], "zebra"), ",")
	for _, want := range []string{"env-var:" + appA + "/ZEBRA_TOKEN", "volume:" + appA + "/zebra-data"} {
		if !strings.Contains(own, want) {
			t.Errorf("viewer missing %q in %s", want, own)
		}
	}
}

func TestSearch_SharedCertificateTargetsAndAgents(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, app := range []string{"web", "secret"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80, Domains: []string{app + ".zebra.test"}}); err != nil {
			t.Fatal(err)
		}
	}
	// One name per app on a single certificate makes it shared.
	seedSANCert(t, db, "web.zebra.test", "secret.zebra.test")
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_z", Name: "zebra-offsite", Provider: "custom", Endpoint: "https://s3.example.invalid", Bucket: "hiddenbucket", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutExternalApp(ctx, store.ExternalApp{Name: "zebra-external", ContainerName: "zebra"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	denied := seedMatrixToken(t, db, "denied", []string{AbilityRoot})
	attachTestPolicy(t, db, "deny-secret", "Deny", "*", "app:secret", store.PrincipalTypeToken, "denied")
	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	agent := mintAgent(t, rt, "agent", []string{AbilityRoot}, agentIdentity{Name: "zebra-bot"})

	for _, tc := range []struct {
		who, token      string
		cert, externals bool
	}{
		{"root", root, true, true},
		{"denied", denied, false, true},
		{"reader", reader, false, false},
		{"agent", agent, true, false},
	} {
		got := strings.Join(doSearch(t, rt, tc.token, "zebra", "limit=100").refs(), ",")
		if has := strings.Contains(got, "certificate:web.zebra.test"); has != tc.cert {
			t.Errorf("%s certificate visible = %v, want %v: %s", tc.who, has, tc.cert, got)
		}
		if has := strings.Contains(got, "external-app:zebra-external"); has != tc.externals {
			t.Errorf("%s external app visible = %v, want %v: %s", tc.who, has, tc.externals, got)
		}
		if !strings.Contains(got, "backup-target:bkt_z") {
			t.Errorf("%s backup target missing: %s", tc.who, got)
		}
	}
	for _, ref := range doSearch(t, rt, root, "hiddenbucket").refs() {
		if strings.HasPrefix(ref, "backup-target:") && strings.Contains(ref, "hiddenbucket") {
			t.Errorf("bucket leaked into ref %q", ref)
		}
	}
}

func seedSANCert(t *testing.T, db *store.DB, domain, san string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain, san},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	key := "certificates/internal/" + domain + "/" + domain + ".crt"
	if err := db.SaveCertStorageValue(context.Background(), key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		t.Fatal(err)
	}
}
