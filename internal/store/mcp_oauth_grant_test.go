package store

import (
	"context"
	"errors"
	"testing"
)

func TestCreateMCPOAuthGrantNeedsClient(t *testing.T) {
	db := openTestDB(t)
	g := MCPOAuthGrant{ID: "g1", ClientID: "gone", UserID: "u1", Resource: "https://x/mcp", RequestID: "r1", ExpiresAt: 99}
	err := db.CreateMCPOAuthGrant(context.Background(), g, "tok1", "hash1", 99, 1)
	if !errors.Is(err, ErrMCPOAuthNotFound) {
		t.Fatalf("grant for missing client: %v", err)
	}
}

// A revoke that lands after the caller loaded the grant must not be outlived by a new token.
func TestRotateMCPOAuthRefreshNeedsALiveGrant(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO mcp_oauth_grants (id, client_id, user_id, scopes, resource, created_at, expires_at) VALUES ('g1', 'c', 'u1', 's', 'r', 1, 99)`,
		`INSERT INTO mcp_oauth_refresh (hash, grant_id, expires_at) VALUES ('h1', 'g1', 99)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if got, _, err := db.RotateMCPOAuthRefresh(ctx, "h1", "h2", 99, "tok2", 2); err != nil || got != MCPRefreshOK {
		t.Fatalf("live grant: %v, %v", got, err)
	}
	if _, err := db.RevokeMCPOAuthGrant(ctx, "g1", 3); err != nil {
		t.Fatal(err)
	}
	if got, _, err := db.RotateMCPOAuthRefresh(ctx, "h2", "h3", 99, "tok3", 4); err != nil || got != MCPRefreshExpired {
		t.Fatalf("revoked grant: %v, %v", got, err)
	}
	if ids, err := db.MCPOAuthGrantTokenIDs(ctx, "g1"); err != nil || len(ids) != 1 {
		t.Fatalf("tokens = %v, %v", ids, err)
	}
}
