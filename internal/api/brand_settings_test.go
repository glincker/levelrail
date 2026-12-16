package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
)

func TestBrandSettingsHandlers(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string) (int, brandSettingsResource) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		var out brandSettingsResource
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	const path = "/api/v1/settings/brand"

	code, got := do(http.MethodGet, path, "")
	if code != http.StatusOK || got.Overrides != (brand.Overrides{}) || got.Effective.Name != testBrand().Name {
		t.Fatalf("fresh = %d %+v", code, got)
	}
	code, got = do(http.MethodPut, path, `{"name":" Acme ","primary_color":"#112233"}`)
	if code != http.StatusOK || got.Overrides.Name != "Acme" || got.Effective.PrimaryColor != "#112233" {
		t.Fatalf("set = %d %+v", code, got)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/brand", nil))
	var pub brand.Brand
	_ = json.Unmarshal(rec.Body.Bytes(), &pub)
	if pub.Name != "Acme" || pub.BinaryName != testBrand().BinaryName {
		t.Fatalf("public brand = %+v, want edited name and file binary name", pub)
	}

	for _, bad := range []string{
		`{"primary_color":"red"}`,
		`{"docs_url":"javascript:alert(1)"}`,
		`{"support_email":"not an email"}`,
		`{"logo_svg":"<svg><script>x</script></svg>"}`,
		`{"logo_svg":"<div></div>"}`,
	} {
		if code, _ := do(http.MethodPut, path, bad); code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d, want 400", bad, code)
		}
	}
	if _, got := do(http.MethodPut, path, `{}`); got.Overrides != (brand.Overrides{}) || got.Effective.Name != testBrand().Name {
		t.Fatalf("cleared = %+v, want file brand", got)
	}
}
