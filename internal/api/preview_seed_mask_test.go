package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewSeedMask_RefusedWithoutRulesAcceptedWithRules(t *testing.T) {
	f := newLifecycleFixture(t)
	cookie := loginTestSession(t, f.rt, f.db)
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", body))
		return rec
	}
	if err := f.db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("save database: %v", err)
	}
	body := `{"database_strategy":"seed","seed_database":"main","seed_mask_profile":"default"}`
	rec := put(body)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "masking_rules_required") {
		t.Fatalf("without rules: status = %d body = %s, want 409 masking_rules_required", rec.Code, rec.Body.String())
	}
	if rec := put(`{"seed_mask_profile":"other"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown profile: status = %d, want 400", rec.Code)
	}

	rule := store.MaskingRule{ID: "r1", Target: "public.users.email", Kind: "null", Params: "{}"}
	if _, err := f.db.SaveMaskingRuleset(context.Background(), store.MaskingRuleset{ID: "rs1", DatabaseName: "main"}, []store.MaskingRule{rule}); err != nil {
		t.Fatalf("save rules: %v", err)
	}
	rec = put(body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"seed_mask_profile":"default"`) || !strings.Contains(rec.Body.String(), `"seed_unmasked":false`) {
		t.Fatalf("with rules: status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = put(`{"seed_mask_profile":""}`)
	if !strings.Contains(rec.Body.String(), `"seed_unmasked":true`) {
		t.Errorf("unmasked seed not flagged: %s", rec.Body.String())
	}
}
