package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/authengine"
)

func TestSCIMReactivationStartsWithoutOldTokens(t *testing.T) {
	h := newSCIMHarness(t)
	ctx := context.Background()
	id := h.createUser("lin@example.com")
	user := h.platformUser(id)
	if rec := h.patch("/Users/"+id, `[{"op":"replace","path":"active","value":false}]`); rec.Code != http.StatusOK {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
	raw, _, err := h.rt.authLib.tokens.MintToken(ctx, authengine.MintInput{OwnerLegacyID: user.ID, Name: "late", Abilities: []string{AbilityRead}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.patch("/Users/"+id, `[{"op":"replace","path":"active","value":true}]`); rec.Code != http.StatusOK {
		t.Fatalf("reactivate: %d %s", rec.Code, rec.Body)
	}
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, "/api/v1/apps", "", raw))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("token from before reactivation: %d, want 401", rec.Code)
	}
}
