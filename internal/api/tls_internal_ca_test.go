package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInternalCAEndpoint(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	cookie := loginTestSession(t, rt, db)
	mux := http.NewServeMux()
	rt.registerTLSInternalCARoutes(mux)
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/tls/internal-ca", ""))
		return rec
	}

	if rec := get(); rec.Code != http.StatusNotFound {
		t.Fatalf("without a CA = %d %s, want 404", rec.Code, rec.Body.String())
	}
	// A trailing extra block stands in for anything that must never be echoed back.
	stored := tlsTrustTestPEM(t, true) + "-----BEGIN EXTRA-----\nAAAA\n-----END EXTRA-----\n"
	if err := db.SaveCertStorageValue(context.Background(), internalCARootKey, []byte(stored)); err != nil {
		t.Fatal(err)
	}
	rec := get()
	if rec.Code != http.StatusOK {
		t.Fatalf("with a CA = %d %s", rec.Code, rec.Body.String())
	}
	var out internalCAResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Subject != "CN=Corp Root" || len(out.Fingerprint) != 95 || out.NotAfter.IsZero() || strings.Contains(out.PEM, "EXTRA") {
		t.Fatalf("unexpected response: %+v", out)
	}
}
