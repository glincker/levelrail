package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPublishHeldDomainWithoutPublicCertificateUsesInternal(t *testing.T) {
	fake := &fakeCFTunnels{tunnels: map[string]map[string]any{}, conns: map[string]int{}, ingress: map[string][]map[string]any{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newFixitRouter(t)
	rt.cloudflareHub = protectHubFake{}
	rt.cloudflareTunnelSecrets = newFakeCloudflareTunnelSecrets()
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Domains: []string{"app.example.com"}}); err != nil {
		t.Fatal(err)
	}
	s, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.ACMEEnabled, s.ACMEEmail = true, "ops@example.com"
	if err := db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	const body = `{"app_id":"web","hostname":"app.example.com","dry_run":true}`
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", body)
	// The zone list loads in the background on first use.
	for deadline := time.Now().Add(5 * time.Second); rec.Code == http.StatusBadRequest && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", body)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"id":"certificate","action":"internal"}`) {
		t.Fatalf("publish plan %d: %s", rec.Code, rec.Body)
	}
}
