package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhookinbox"
)

const inboxTestSecret = "inbox-test-signing-secret"

type inboxEnv struct {
	rt      *Router
	db      *store.DB
	cookie  *http.Cookie
	secrets *fakeGitSourceSecrets
}

type fixedInboxTarget string

func (f fixedInboxTarget) PrepareTarget(context.Context, *store.DesiredService) (string, error) {
	return string(f), nil
}

func newInboxEnv(t *testing.T) *inboxEnv {
	t.Helper()
	db := openTestDB(t)
	secrets := newFakeGitSourceSecrets()
	rt := NewRouter(discardLogger(), testBrand(), db, WithGitSourceSecrets(secrets))
	e := &inboxEnv{rt: rt, db: db, cookie: loginTestSession(t, rt, db), secrets: secrets}
	seedScheduledTaskApp(t, db, "web")
	seedScheduledTaskApp(t, db, "other")
	e.set(t, runtimesettings.KeyWebhookInboxEnabled, `true`)
	return e
}

func (e *inboxEnv) set(t *testing.T, key, value string) {
	t.Helper()
	if _, err := e.rt.runtimeSettings.Set(context.Background(), key, json.RawMessage(value), "test"); err != nil {
		t.Fatal(err)
	}
}

func (e *inboxEnv) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func (e *inboxEnv) createHook(t *testing.T) webhookInboxHookResource {
	t.Helper()
	rec := e.do(authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/web/inbox",
		`{"name":"payments","mode":"timestamped","target_path":"/hooks","secret":"`+inboxTestSecret+`"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create hook: %d %s", rec.Code, rec.Body.String())
	}
	var h webhookInboxHookResource
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	return h
}

func signedInboxRequest(url, secret, body string) *http.Request {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set(webhookinbox.HeaderTimestamp, ts)
	req.Header.Set(webhookinbox.HeaderSignature, webhookinbox.Sign([]byte(secret), ts, []byte(body)))
	return req
}

func (e *inboxEnv) deliveries(t *testing.T, hookID string) []webhookInboxDeliveryResource {
	t.Helper()
	rec := e.do(authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/web/inbox/"+hookID+"/deliveries", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list deliveries: %d %s", rec.Code, rec.Body.String())
	}
	var out []webhookInboxDeliveryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWebhookInboxIntake(t *testing.T) {
	e := newInboxEnv(t)
	h := e.createHook(t)

	if rec := e.do(signedInboxRequest(h.URLPath, "a-different-signing-secret", `{"n":1}`)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature: %d", rec.Code)
	}
	e.secrets.resolveErr = errors.New("sealed store unavailable")
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unreadable secret: %d", rec.Code)
	}
	e.secrets.resolveErr = nil
	if rec := e.do(signedInboxRequest(h.URLPath+"x", inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusNotFound {
		t.Fatalf("wrong address: %d", rec.Code)
	}
	if got := e.deliveries(t, h.ID); len(got) != 0 {
		t.Fatalf("refused calls stored %d deliveries", len(got))
	}

	e.set(t, runtimesettings.KeyWebhookInboxAppMaxPending, `1`)
	first := signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)
	repeat := first.Clone(context.Background())
	repeat.Body = io.NopCloser(strings.NewReader(`{"n":1}`))
	if rec := e.do(first); rec.Code != http.StatusAccepted {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(repeat); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":2}`)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("full: %d", rec.Code)
	}
	if got := e.deliveries(t, h.ID); len(got) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(got))
	}

	e.set(t, runtimesettings.KeyWebhookInboxEnabled, `false`)
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":3}`)); rec.Code != http.StatusNotFound {
		t.Fatalf("turned off: %d", rec.Code)
	}
}

func TestWebhookInboxScopedToAppAndIncarnation(t *testing.T) {
	e := newInboxEnv(t)
	h := e.createHook(t)
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusAccepted {
		t.Fatalf("accept: %d", rec.Code)
	}
	if rec := e.do(authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/other/inbox/"+h.ID+"/deliveries", "")); rec.Code != http.StatusNotFound {
		t.Fatalf("cross app: %d", rec.Code)
	}

	if err := e.db.DeleteDesiredService(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	seedScheduledTaskApp(t, e.db, "web")
	rec := e.do(authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/web/inbox", ""))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), h.ID) {
		t.Fatalf("recreated app sees old hook: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":2}`)); rec.Code != http.StatusNotFound {
		t.Fatalf("old address: %d", rec.Code)
	}
}

func TestWebhookInboxReplay(t *testing.T) {
	e := newInboxEnv(t)
	var path, signature string
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, signature = r.URL.Path, r.Header.Get(webhookinbox.HeaderReplaySignature)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer app.Close()
	e.rt.hookInbox.target = fixedInboxTarget(app.URL)
	h := e.createHook(t)
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusAccepted {
		t.Fatalf("accept: %d", rec.Code)
	}
	url := "/api/v1/apps/web/inbox/" + h.ID + "/deliveries/" + e.deliveries(t, h.ID)[0].ID + "/replay"

	reader := mintTokenBody(t, e.rt, e.cookie, `{"name":"reader","abilities":["read","write"]}`)
	req := httptest.NewRequest(http.MethodPost, url, nil)
	req.Header.Set("Authorization", "Bearer "+reader.Token)
	if rec := e.do(req); rec.Code != http.StatusForbidden {
		t.Fatalf("replay without deploy: %d", rec.Code)
	}

	rec := e.do(authedRequest(t, e.cookie, http.MethodPost, url, ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"delivered"`) {
		t.Fatalf("replay: %d %s", rec.Code, rec.Body.String())
	}
	if path != "/hooks" || signature == "" {
		t.Fatalf("app received path %q, signature present %v", path, signature != "")
	}
}

// dbInboxSecrets also writes the rows the real secrets manager would, so their removal is visible.
type dbInboxSecrets struct {
	*fakeGitSourceSecrets
	db *store.DB
}

func (d dbInboxSecrets) SetValue(ctx context.Context, name, key, value string) error {
	if err := d.db.SaveServiceDEK(ctx, name, []byte("wrapped")); err != nil {
		return err
	}
	if err := d.db.SaveSecretValue(ctx, name, key, []byte("sealed")); err != nil {
		return err
	}
	return d.fakeGitSourceSecrets.SetValue(ctx, name, key, value)
}

func (e *inboxEnv) storedSecrets(t *testing.T) int {
	t.Helper()
	n := 0
	for name := range e.secrets.values {
		ok, err := e.db.HasSecretValue(context.Background(), name, webhookInboxSecretKey)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			n++
		}
	}
	return n
}

func newStoredSecretInboxEnv(t *testing.T) *inboxEnv {
	t.Helper()
	e := newInboxEnv(t)
	e.rt.gitSourceSecrets = dbInboxSecrets{e.secrets, e.db}
	return e
}

func TestWebhookInboxRemovesUnusedSecrets(t *testing.T) {
	e := newStoredSecretInboxEnv(t)
	h := e.createHook(t)
	rec := e.do(authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/web/inbox",
		`{"name":"payments","mode":"timestamped","secret":"`+inboxTestSecret+`"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("taken name: %d %s", rec.Code, rec.Body.String())
	}
	if n := e.storedSecrets(t); n != 1 {
		t.Fatalf("stored secrets after refused create = %d, want 1", n)
	}
	if rec := e.do(authedRequest(t, e.cookie, http.MethodDelete, "/api/v1/apps/web/inbox/"+h.ID, "")); rec.Code != http.StatusNoContent {
		t.Fatalf("delete hook: %d %s", rec.Code, rec.Body.String())
	}
	if n := e.storedSecrets(t); n != 0 {
		t.Fatalf("stored secrets after hook delete = %d, want 0", n)
	}
}

func TestWebhookInboxSurvivesRestoreAndPurge(t *testing.T) {
	e := newStoredSecretInboxEnv(t)
	h := e.createHook(t)
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusAccepted {
		t.Fatalf("accept: %d", rec.Code)
	}
	do := func(method, target string) {
		t.Helper()
		rec := e.do(authedRequest(t, e.cookie, method, target, `{"confirm":"web"}`))
		if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
		}
	}

	do(http.MethodDelete, "/api/v1/apps/web")
	do(http.MethodPost, "/api/v1/recently-deleted/app/web/restore")
	if got := e.deliveries(t, h.ID); len(got) != 1 {
		t.Fatalf("deliveries after restore = %d, want 1", len(got))
	}
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":2}`)); rec.Code != http.StatusAccepted {
		t.Fatalf("accept after restore: %d %s", rec.Code, rec.Body.String())
	}

	do(http.MethodDelete, "/api/v1/apps/web")
	if n := e.storedSecrets(t); n != 1 {
		t.Fatalf("soft delete dropped the signing secret")
	}
	do(http.MethodDelete, "/api/v1/recently-deleted/app/web")
	if n := e.storedSecrets(t); n != 0 {
		t.Fatalf("stored secrets after purge = %d, want 0", n)
	}
	if _, err := e.db.GetWebhookInboxHook(context.Background(), h.ID); !errors.Is(err, store.ErrWebhookInboxNotFound) {
		t.Fatalf("hook after purge: %v", err)
	}
}

func TestWebhookInboxReplayRespectsWakeHold(t *testing.T) {
	e := newInboxEnv(t)
	ctx := context.Background()
	e.rt.hookInbox.target = fixedInboxTarget("http://127.0.0.1:1")
	e.set(t, runtimesettings.KeyWebhookInboxWakeEnabled, `true`)
	h := e.createHook(t)
	if rec := e.do(signedInboxRequest(h.URLPath, inboxTestSecret, `{"n":1}`)); rec.Code != http.StatusAccepted {
		t.Fatalf("accept: %d", rec.Code)
	}
	id := e.deliveries(t, h.ID)[0].ID
	if err := e.db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetAppExpiry(ctx, store.AppExpiry{AppName: "web", ExpiresAt: "2000-01-01T00:00:00Z", SetAt: "2000-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	expiry, err := e.db.GetAppExpiry(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.db.MarkAppExpiry(ctx, *expiry, "", "2000-01-01T00:00:00Z", "sweep", ""); err != nil || !ok {
		t.Fatalf("stop expiry: %v %v", ok, err)
	}
	rec := e.do(authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/web/inbox/"+h.ID+"/deliveries/"+id+"/replay", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "expired") {
		t.Fatalf("replay to expired app: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.deliveries(t, h.ID)[0]; got.Attempts != 0 {
		t.Fatalf("attempts = %d, want 0", got.Attempts)
	}
}

func TestWebhookInboxRefusals(t *testing.T) {
	e := newInboxEnv(t)
	h := e.createHook(t)
	const sent = "a-different-signing-secret"
	var signature string
	for range 2 {
		req := signedInboxRequest(h.URLPath, sent, `{"private":"payload"}`)
		signature = req.Header.Get(webhookinbox.HeaderSignature)
		if rec := e.do(req); rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad signature: %d", rec.Code)
		}
	}
	e.do(signedInboxRequest(h.URLPath+"x", sent, `{}`))
	e.do(signedInboxRequest("/api/v1/hooks/inbox/nope/tok", sent, `{}`))

	list := e.do(authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/web/inbox", "")).Body.String()
	if !strings.Contains(list, `"reason":"bad_signature"`) || !strings.Contains(list, `"count":2`) {
		t.Fatalf("refusal not listed: %s", list)
	}
	for _, leak := range []string{"payload", signature, inboxTestSecret, sent} {
		if strings.Contains(list, leak) {
			t.Fatalf("list carries refused content %q", leak)
		}
	}
	if n := len(e.rt.hookInbox.refused.m); n != 1 {
		t.Fatalf("records = %d, want 1 (existing hooks only)", n)
	}
}
