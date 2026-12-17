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

func TestTLSLibraryRequestSweepSkipsBadRowAndWipesOnce(t *testing.T) {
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
	if _, err := db.ExecContext(ctx, `INSERT INTO tls_library_requests (id, name, sans, key_algorithm, csr_pem, secret_ref, status, created_at)
		VALUES ('bad', 'bad', 'not json', '', '', 'x', ?, '2000-01-01T00:00:00Z')`, store.TLSLibraryRequestPending); err != nil {
		t.Fatal(err)
	}
	if err := rt.sweepTLSLibraryRequests(ctx, time.Now().AddDate(0, 0, 31)); err == nil {
		t.Fatal("bad row not reported")
	}
	got, _, _ := db.GetTLSLibraryRequest(ctx, req.ID)
	if got.Status != store.TLSLibraryRequestExpired || got.SecretRef != "" {
		t.Fatalf("after sweep status = %s, ref = %q", got.Status, got.SecretRef)
	}
	do(http.MethodDelete, base+"/"+req.ID, "", http.StatusConflict)
	do(http.MethodDelete, base+"/"+req.ID+"/record", "", http.StatusNoContent)
}
