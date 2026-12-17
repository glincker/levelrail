package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestTLSLibraryRequestExpiryAndDelete(t *testing.T) {
	secrets := resolvingTLSCertSecrets{newFakeDomainTLSCertSecrets()}
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	mux := http.NewServeMux()
	rt.registerTLSLibraryRequestRoutes(mux)
	do := func(method, path, body string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	const base = "/api/v1/tls/library-requests"
	var req tlsLibraryRequestResource
	if err := json.Unmarshal(do(http.MethodPost, base, `{"sans":["a.example.com"]}`, http.StatusCreated), &req); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	stored, _, _ := db.GetTLSLibraryRequest(ctx, req.ID)
	keyAt := stored.SecretRef + "/" + store.DomainTLSCertPrivateKeyEnvKey

	do(http.MethodDelete, base+"/"+req.ID+"/record", "", http.StatusConflict)
	if err := rt.sweepTLSLibraryRequests(ctx, time.Now()); err != nil || secrets.values[keyAt] == "" {
		t.Fatalf("a fresh request lost its key: %v", err)
	}
	if err := rt.sweepTLSLibraryRequests(ctx, time.Now().AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	got, _, _ := db.GetTLSLibraryRequest(ctx, req.ID)
	if _, ok := secrets.values[keyAt]; ok || got.Status != store.TLSLibraryRequestExpired {
		t.Fatalf("expired row kept key bytes or status = %s", got.Status)
	}
	do(http.MethodDelete, base+"/"+req.ID+"/record", "", http.StatusNoContent)
	do(http.MethodGet, base+"/"+req.ID, "", http.StatusNotFound)
}

func TestTLSServedResultSurvivesRestart(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	now := time.Now().UTC().Truncate(time.Second)
	rt.saveTLSServedResult(context.Background(), tlsServedResponse{CheckedAt: &now, Hosts: []tlsServedHost{{Host: "a.example.com", Status: tlsServedOK}}})
	tlsServedStates.Delete(rt)
	rt.loadTLSServedResult(context.Background())
	last := rt.tlsServed().last
	if last.CheckedAt == nil || !last.CheckedAt.Equal(now) || len(last.Hosts) != 1 {
		t.Fatalf("restored = %+v", last)
	}
	if b, err := db.GetTLSServedResult(context.Background()); err != nil || b == nil {
		t.Fatalf("stored = %q %v", b, err)
	}
}
