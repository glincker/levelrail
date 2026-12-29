package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

func TestRevokeAgentTokens_OwnedTokenAndPendingCode(t *testing.T) {
	rt, db, tokens := gateFixture(t, "operate", []string{"dev"})
	ctx := context.Background()
	now := time.Now()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{AbilityRead}, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	raw, rec, err := rt.authLib.tokens.MintToken(ctx, authengine.MintInput{OwnerLegacyID: "member", Name: "owned", Abilities: []string{AbilityRead}, AgentName: "helper"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "owned", Name: "owned", TokenHash: rec.HashHex, Abilities: []string{AbilityRead}, CreatedAt: now, AgentName: "helper", OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.authLib.tokens.LinkToken(ctx, "owned", rec.EngineID); err != nil {
		t.Fatal(err)
	}
	if got := gateDo(rt, "GET", "/api/v1/apps", raw, ""); got.Code != 200 {
		t.Fatalf("before: %d %s", got.Code, got.Body.String())
	}

	if err := db.CreateMCPOAuthClient(ctx, store.MCPOAuthClient{ID: "c1", Name: "client", CreatedAt: now.Unix()}); err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Hour).Unix()
	if err := db.CreateMCPOAuthRequest(ctx, store.MCPOAuthRequest{ID: "r1", ClientID: "c1", ExpiresAt: later}, now.Unix()); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.DecideMCPOAuthRequest(ctx, "r1", "member", true, []string{AbilityRead}, "hash", later, now.Unix()); err != nil || !ok {
		t.Fatalf("decide = %v, %v", ok, err)
	}

	if got := gateDo(rt, "POST", "/api/v1/settings/ai-control/revoke-agent-tokens", tokens["human-root"], ""); got.Code != 200 {
		t.Fatalf("revoke: %d %s", got.Code, got.Body.String())
	}
	if got := gateDo(rt, "GET", "/api/v1/apps", raw, ""); got.Code != 401 {
		t.Errorf("after: %d, want 401", got.Code)
	}
	if _, _, err := db.ConsumeMCPOAuthCode(ctx, "hash", time.Now().Unix()); err == nil {
		t.Error("approved code still redeemable")
	}
}
