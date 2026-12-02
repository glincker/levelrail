package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestImportDashboardURLRefusals(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	for name, body := range map[string]string{
		"plain http": `{"url":"http://example.com/a.yaml"}`,
		"userinfo":   `{"url":"https://someone@example.com/a.yaml"}`,
		"odd port":   `{"url":"https://example.com:8443/a.yaml"}`,
		"loopback":   `{"url":"https://127.0.0.1/a.yaml"}`,
		"empty":      `{"url":""}`,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/dashboards/import-url?preview=1", body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400: %s", name, rec.Code, rec.Body.String())
		}
	}
}
