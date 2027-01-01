package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/webhookinbox"
)

func (e *inboxEnv) testSend(t *testing.T, hookID string) *httptest.ResponseRecorder {
	t.Helper()
	req := authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/web/inbox/"+hookID+"/test", "")
	req.SetPathValue("name", "web")
	req.SetPathValue("id", hookID)
	rec := httptest.NewRecorder()
	e.rt.handleTestWebhookInboxHook(rec, req)
	return rec
}

func TestWebhookInboxTestSend(t *testing.T) {
	e := newInboxEnv(t)
	var calls int
	var body, signature, timestamp string
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		signature, timestamp = r.Header.Get(webhookinbox.HeaderReplaySignature), r.Header.Get(webhookinbox.HeaderReplayTimestamp)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer app.Close()
	e.rt.hookInbox.target = fixedInboxTarget(app.URL)
	h := e.createHook(t)

	rec := e.testSend(t, h.ID)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status_code":418`) || !strings.Contains(rec.Body.String(), `"delivered":false`) {
		t.Fatalf("test send: %d %s", rec.Code, rec.Body.String())
	}
	if signature != webhookinbox.Sign([]byte(inboxTestSecret), timestamp, []byte(body)) {
		t.Fatal("sample was not signed with the hook secret")
	}
	if strings.Contains(rec.Body.String(), inboxTestSecret) || strings.Contains(rec.Body.String(), signature) {
		t.Fatal("response carries the secret or the signature")
	}
	if got := e.deliveries(t, h.ID); len(got) != 0 {
		t.Fatalf("test send stored %d deliveries", len(got))
	}

	off := e.do(authedRequest(t, e.cookie, http.MethodPut, "/api/v1/apps/web/inbox/"+h.ID, `{"enabled":false}`))
	if off.Code != http.StatusOK {
		t.Fatalf("disable: %d", off.Code)
	}
	if rec := e.testSend(t, h.ID); rec.Code != http.StatusConflict {
		t.Fatalf("disabled hook: %d %s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("app calls = %d, want 1", calls)
	}
}
