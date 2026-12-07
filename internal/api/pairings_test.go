package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPairings_ListRevokeAndSingleUse(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ctx := context.Background()

	code := newCLIPairing(t, rt, admin)
	now := time.Now()
	tok := store.NodeJoinToken{ID: "njt_test", TokenHash: "hash-fake", CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
	if err := db.SaveNodeJoinToken(ctx, tok); err != nil {
		t.Fatal(err)
	}

	if err := db.MarkNodeJoinTokenUsed(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkNodeJoinTokenUsed(ctx, tok.ID); err == nil {
		t.Fatal("enrollment token accepted twice")
	}
	if err := db.ReleaseNodeJoinToken(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}

	rec := serveMobile(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/pairings", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{code.Code, normalizeCLIPairingCode(code.Code), "hash-fake", "code_hash", "token_hash"} {
		if strings.Contains(body, secret) {
			t.Errorf("list leaks %q: %s", secret, body)
		}
	}
	var rows []pairingResource
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, p := range rows {
		kinds[p.Kind] = p.ID
	}
	if kinds["cli"] == "" || kinds["node"] != "njt_test" {
		t.Fatalf("rows = %+v", rows)
	}

	for _, kind := range []string{"cli", "node"} {
		del := serveMobile(rt, authedRequest(t, admin, http.MethodDelete, "/api/v1/pairings/"+kind+"/"+kinds[kind], ""))
		if del.Code != http.StatusNoContent {
			t.Fatalf("revoke %s = %d %s", kind, del.Code, del.Body.String())
		}
	}
	again := serveMobile(rt, authedRequest(t, admin, http.MethodDelete, "/api/v1/pairings/node/njt_test", ""))
	if again.Code != http.StatusNotFound {
		t.Errorf("second revoke = %d", again.Code)
	}
	left, err := db.ListActivePairings(ctx, time.Now())
	if err != nil || len(left) != 0 {
		t.Errorf("left after revoke = %+v (%v)", left, err)
	}
}

func TestPairings_JoinTokenTTLCapped(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.joinTokenTTL = 3 * time.Hour
	got := rt.joinTokenTTLFor(context.Background(), false)
	if got > rt.pairingMaxTTL(context.Background()) || got <= 0 {
		t.Fatalf("join token ttl = %v, want at most the pairing cap", got)
	}
}
