package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHandleStaleSecrets_RespectsAgeLimitAndHidesValues(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithStaleSecretCounter(db), WithSecretRotationWarnAge(24*time.Hour))
	ctx := context.Background()
	if err := db.SaveServiceDEK(ctx, "web", []byte("dek")); err != nil {
		t.Fatalf("SaveServiceDEK() error = %v", err)
	}
	for _, k := range []string{"OLD_KEY", "NEW_KEY"} {
		if err := db.SaveSecretValue(ctx, "web", k, []byte("ct-fake")); err != nil {
			t.Fatalf("SaveSecretValue() error = %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE service_secret_values SET updated_at = ? WHERE env_key = ?`,
		time.Now().Add(-72*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"), "OLD_KEY"); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.handleStaleSecrets(rec, httptest.NewRequest(http.MethodGet, "/api/v1/secrets/stale", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got staleSecretsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Total != 1 || len(got.Items) != 1 || got.Items[0].Key != "OLD_KEY" || got.Items[0].Owner != "web" || got.MaxAgeDays != 1 {
		t.Fatalf("report = %+v, want only OLD_KEY on web with a 1 day limit", got)
	}
	if strings.Contains(rec.Body.String(), "ct-fake") {
		t.Error("report leaked stored value material")
	}
}
