package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func postForm(rt *Router, target string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestStatusSubscribers_SubscribeConfirmNotifyUnsubscribe(t *testing.T) {
	db := openTestDB(t)
	provider := &fakeMailProvider{}
	rt := NewRouter(discardLogger(), testBrand(), db, WithStatusPage(db, statuspage.Config{}, 100), WithEmailSender(provider))
	cookie := loginTestSession(t, rt, db)
	enableStatusPage(t, rt, cookie)
	on := false
	rt.runtimeSettings = runtimesettings.New(nil, func(k string) (string, bool) {
		if k == "APP_STATUS_EMAIL_SUBSCRIPTIONS" && on {
			return "true", true
		}
		return "", false
	})

	if rec := postForm(rt, statusSubscribePath, url.Values{"email": {"a@example.com"}}); rec.Code != http.StatusNotFound {
		t.Fatalf("subscribe while off = %d, want 404", rec.Code)
	}
	on = true
	if body := publicGet(rt, "/public/status").Body.String(); !strings.Contains(body, statusSubscribePath) {
		t.Error("public page has no subscribe form while on")
	}

	if rec := postForm(rt, statusSubscribePath, url.Values{"email": {"bot@example.com"}, "website": {"x"}}); rec.Code != http.StatusOK || len(provider.messages()) != 0 {
		t.Fatalf("honeypot = %d, mails %d", rec.Code, len(provider.messages()))
	}
	if rec := postForm(rt, statusSubscribePath, url.Values{"email": {"a@example.com"}}); rec.Code != http.StatusOK {
		t.Fatalf("subscribe = %d", rec.Code)
	}
	for i := 0; i < 200 && len(provider.messages()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	msgs := provider.messages()
	if len(msgs) != 1 {
		t.Fatalf("confirmation mails = %d", len(msgs))
	}
	tok := regexp.MustCompile(`t=([0-9a-zA-Z%_-]+)`).FindStringSubmatch(msgs[0].Text)[1]

	if rec := postForm(rt, statusConfirmPath+"?t=wrong", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad token = %d", rec.Code)
	}
	if rec := postForm(rt, statusConfirmPath+"?t="+tok, nil); rec.Code != http.StatusOK {
		t.Fatalf("confirm = %d", rec.Code)
	}
	if rec := postForm(rt, statusConfirmPath+"?t="+tok, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("token reuse = %d, want 400", rec.Code)
	}

	inc := store.StatusIncident{ID: "sub1", Kind: statuspage.IncidentKind, Title: "Public outage", Status: "investigating", Impact: "minor", StartsAt: time.Now().UTC().Add(-time.Hour)}
	if err := db.SaveStatusIncident(context.Background(), inc); err != nil {
		t.Fatal(err)
	}
	rt.notifyStatusSubscribers(context.Background(), "sub1", true, false)
	msgs = provider.messages()
	if len(msgs) != 2 || msgs[1].To != "a@example.com" || msgs[1].Headers["List-Unsubscribe-Post"] == "" {
		t.Fatalf("incident mails = %+v", msgs)
	}
	unsub := regexp.MustCompile(`/mail/unsubscribe\?t=\S+`).FindString(msgs[1].Text)
	if unsub == "" {
		t.Fatalf("no unsubscribe link: %s", msgs[1].Text)
	}
	if rec := postForm(rt, unsub, nil); rec.Code != http.StatusOK {
		t.Fatalf("unsubscribe = %d", rec.Code)
	}
	rt.notifyStatusSubscribers(context.Background(), "sub1", true, false)
	if n := len(provider.messages()); n != 2 {
		t.Fatalf("mail sent after unsubscribe: %d", n)
	}

	rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/status-page/subscribers", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"confirmed":1`) {
		t.Fatalf("admin list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/status-page/subscribers/export", ""); !strings.Contains(rec.Body.String(), "a@example.com") {
		t.Fatalf("export = %s", rec.Body.String())
	}
}
