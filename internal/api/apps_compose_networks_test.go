package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const undeclaredNetworkComposeYAML = `
services:
  web:
    image: nginx:1.27
    networks: [backend]
`

func TestHandleDeployCompose_UndeclaredNetwork(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		return rec
	}
	preview := func(query string) composePreviewResponse {
		rec := post("/api/v1/compose/preview"+query, undeclaredNetworkComposeYAML)
		var out composePreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode preview %d: %v: %s", rec.Code, err, rec.Body.String())
		}
		return out
	}

	rec := post("/api/v1/apps/fresh/compose", undeclaredNetworkComposeYAML)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "backend: {}") {
		t.Fatalf("new app: status = %d body = %s, want 400 with the fix", rec.Code, rec.Body.String())
	}
	if preview("").Valid {
		t.Error("preview without an app is valid, want refused like a new app")
	}

	if rec := post("/api/v1/apps/myapp/compose", webOnlyComposeYAML); rec.Code != http.StatusOK {
		t.Fatalf("seed: status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = post("/api/v1/apps/myapp/compose", undeclaredNetworkComposeYAML)
	if rec.Code != http.StatusOK {
		t.Fatalf("existing app: status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got composeDeployResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	summary := composeDeploySummary(got)
	if !strings.Contains(summary, "1 service(s)") || !strings.Contains(summary, "backend: {}") {
		t.Errorf("summary = %q, want the warning for push and webhook results", summary)
	}
	var warned bool
	for _, n := range got.Notices {
		warned = warned || n.Level == "warning" && strings.Contains(n.Message, "backend: {}")
	}
	if !warned {
		t.Errorf("notices = %+v, want the undeclared network warning", got.Notices)
	}
	if p := preview("?app=myapp"); !p.Valid {
		t.Errorf("preview of an existing app: errors = %v, want valid", p.Errors)
	}
	if p := preview("?app=fresh"); p.Valid {
		t.Error("preview of a missing app is valid, want refused")
	}
}
