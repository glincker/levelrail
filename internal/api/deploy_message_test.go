package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeployMessage_KeptAsTheDeploysNote(t *testing.T) {
	t.Parallel()
	rt, _, cookie := newTimelineRouter(t)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	const path = "/api/v1/apps/web/deploys"
	if rec := do(http.MethodPost, path, `{"image":"nginx:2","message":"two\nlines"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "message: ") {
		t.Fatalf("multi line = %d %s, want 400 naming message", rec.Code, rec.Body.String())
	}
	rec := do(http.MethodPost, path, `{"image":"nginx:2","message":"fix checkout"}`)
	if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), "deploy message") {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
	if got := do(http.MethodGet, "/api/v1/apps/web/deploy-attempts", ""); !strings.Contains(got.Body.String(), `"note":"fix checkout"`) {
		t.Errorf("attempts = %s, want the message as the note", got.Body.String())
	}
}

func TestDeployMessage_WarnsWhenNoAttemptExistsYet(t *testing.T) {
	t.Parallel()
	rt, _, _ := newTimelineRouter(t)
	ctx := context.WithValue(context.Background(), deployMessageKey{}, deployMessage{text: "x", by: "me"})
	if got := rt.deployWarning(ctx, "web", "", "image unverified"); got != "image unverified; "+deployMessageDropped {
		t.Errorf("warning = %q", got)
	}
	if got := rt.deployWarning(context.Background(), "web", "", ""); got != "" {
		t.Errorf("no message must not warn: %q", got)
	}
}
