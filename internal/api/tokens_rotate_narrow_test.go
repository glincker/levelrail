package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestReadTokenRotatesItselfWithoutGaining(t *testing.T) {
	rt, _, cookie := newGraceRouter(t)
	tok := mintTokenBody(t, rt, cookie, `{"name":"device","abilities":["read"],"expires_in_days":7}`)
	other := mintTokenBody(t, rt, cookie, `{"name":"other","abilities":["read"]}`)

	if rec := rotateWithBearer(t, rt, tok.Token, other.ID); rec.Code != http.StatusForbidden {
		t.Fatalf("rotating another token = %d, want 403", rec.Code)
	}
	out := decodeRotation(t, rotateWithBearer(t, rt, tok.Token, tok.ID))
	if !slices.Equal(out.Abilities, []string{AbilityRead}) {
		t.Fatalf("abilities = %v, want read only", out.Abilities)
	}
	if out.ExpiresAt == nil || out.ExpiresAt.After(time.Now().Add(7*24*time.Hour)) {
		t.Fatalf("expires_at = %v, want within the old lifetime", out.ExpiresAt)
	}
	if rec := rotateWithBearer(t, rt, tok.Token, tok.ID); rec.Code != http.StatusConflict {
		t.Fatalf("second rotation in grace = %d, want 409", rec.Code)
	}
}

func TestRotationExpiryKeepsAShortLifetime(t *testing.T) {
	rt, _, _ := newGraceRouter(t)
	created := time.Now().Add(-30 * time.Minute)
	expires := created.Add(time.Hour)
	got, problem := rt.rotationExpiry(context.Background(), tokenResource{CreatedAt: created, ExpiresAt: &expires}, false)
	if problem != "" || got == nil || got.After(time.Now().Add(time.Hour)) {
		t.Fatalf("expiry = %v (%q), want at most one hour out", got, problem)
	}
}

func TestAgentTokenCannotBeRotated(t *testing.T) {
	rt, db, cookie := newGraceRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/agents", `{"name":"coder","client_kind":"claude-code","abilities":["read"]}`)
	var created agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body.String())
	}
	links, err := rt.agents.AgentTokenIDs(ctx)
	if err != nil || len(links) != 1 {
		t.Fatalf("agent token links = %v, err %v", links, err)
	}
	for tokenID := range links {
		if rec := rotateWithBearer(t, rt, created.Token, tokenID); rec.Code != http.StatusForbidden {
			t.Fatalf("agent self rotation = %d %s, want 403", rec.Code, rec.Body.String())
		}
		if rec := rotateAs(t, rt, cookie, tokenID); rec.Code != http.StatusConflict {
			t.Fatalf("session rotation of an agent token = %d %s, want 409", rec.Code, rec.Body.String())
		}
	}
}
