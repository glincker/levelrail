package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

const wantPromoteSBOMURL = "/api/v1/apps/web-staging/deployments/dep_vuln/sbom?download=true"

func TestPromotePreviewLinksStoredSBOM(t *testing.T) {
	rt, cookie := seedScannedPromotion(t, false)
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web-staging/promote/preview?to=env_prod", "")
	var got promotePreviewResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d err %v body %s", rec.Code, err, rec.Body.String())
	}
	if got.SBOMURL != wantPromoteSBOMURL {
		t.Fatalf("sbom_url = %q, want %q", got.SBOMURL, wantPromoteSBOMURL)
	}
}

func TestBulkPromotePreviewLinksStoredSBOM(t *testing.T) {
	rt, cookie := seedScannedBulk(t)
	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/projects/proj_1/environments/promote-preview?from=env_stg&to=env_prod", "")
	var preview environmentPromotePreview
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d err %v body %s", rec.Code, err, rec.Body.String())
	}
	if len(preview.Apps) != 1 || preview.Apps[0].SBOMURL != wantPromoteSBOMURL {
		t.Fatalf("apps = %+v, want the changed row to link the stored SBOM", preview.Apps)
	}
}

func TestPromoteSBOMURLEmptyWithoutSBOM(t *testing.T) {
	rt, _ := seedScannedPromotion(t, false)
	if rt.promoteSBOMURL(t.Context(), "web-staging", "levelrail/web:other") != "" {
		t.Fatal("an image with no deploy attempt must not get a link")
	}
	if rt.promoteSBOMURL(t.Context(), "web-staging", "") != "" {
		t.Fatal("an empty image must not get a link")
	}
}
