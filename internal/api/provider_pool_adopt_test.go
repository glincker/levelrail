package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision/hostingerfake"
	"github.com/glincker/levelrail/internal/store"
)

func TestAdoptSSHKeyIsPublicOnlyAndStable(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	rt, cookie, secrets := hostingerAccountRouter(t, fake.URL)
	code, first := teamDo(t, rt, http.MethodGet, "/api/v1/provider-pool/ssh-key", "", withCookie(cookie))
	if code != http.StatusOK || !strings.Contains(first, "ssh-ed25519 ") {
		t.Fatalf("ssh-key = %d %s", code, first)
	}
	if strings.Contains(first, "PRIVATE KEY") {
		t.Fatal("the route returned private key material")
	}
	stored := secrets.values[adoptKeyService+"/"+adoptKeyEnv]
	if !strings.Contains(stored, "PRIVATE KEY") {
		t.Fatal("the private half must be sealed in the secret store")
	}
	if _, second := teamDo(t, rt, http.MethodGet, "/api/v1/provider-pool/ssh-key", "", withCookie(cookie)); second != first {
		t.Fatal("the key must be minted once")
	}
}

func TestAdoptRefusesAgentTokens(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	rt, _, _ := hostingerAccountRouter(t, fake.URL)
	db := rt.apps.(*store.DB)
	ctx := context.Background()
	owner := store.User{ID: "user_adopt", Email: "adopt@example.com", DisplayName: "O", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	if err := db.CreateUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("adopt-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/cloud-accounts/a1/machines/101/adopt", "/api/v1/cloud-accounts/a1/machines/adopt", "/api/v1/provider-pool/adoptions/x/cancel"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"machine_ids":["101"]}`))
		req.Header.Set("Authorization", "Bearer adopt-agent")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("agent POST %s = %d %s, want 403", path, rec.Code, rec.Body)
		}
	}
	for _, path := range []string{"/api/v1/provider-pool/ssh-key", "/api/v1/provider-pool/adoptions", "/api/v1/provider-pool/adoptions/x"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer adopt-agent")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("agent GET %s = %d %s, want 403", path, rec.Code, rec.Body)
		}
	}
}
