package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeRequestSecrets struct {
	SecretSetter
	saved map[string]string
}

func (f fakeRequestSecrets) SetValueGuarded(_ context.Context, svc, key, v string, _ bool) error {
	f.saved[svc+"/"+key] = v
	return nil
}

func (fakeRequestSecrets) ListKeys(context.Context, string) ([]store.SecretKeyInfo, error) {
	return nil, nil
}

func submitSecretRequest(rt *Router, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/public/secret-requests/"+token, strings.NewReader(body))
	req.SetPathValue("token", token)
	req.RemoteAddr = "192.0.2.20:1234"
	rec := httptest.NewRecorder()
	rt.handleFulfillSecretRequest(rec, req)
	return rec
}

func TestSecretRequestIsAnsweredOnceAndNeverEchoes(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	owner := storeUserWithAbilitiesForTest(t, db, "asker@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	secrets := fakeRequestSecrets{saved: map[string]string{}}
	rt.secrets = secrets
	now := time.Now()
	for token, ttl := range map[string]time.Duration{"live": time.Hour, "old": -time.Minute} {
		if err := db.CreateSecretRequest(ctx, store.SecretRequest{
			ID: token, TokenHash: hashShareToken(token), App: "web", Fields: []string{"API_KEY"},
			OwnerType: "session", OwnerID: owner.ID, CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(ttl),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if rec := submitSecretRequest(rt, "live", `{"values":{"OTHER":"x"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unasked field = %d", rec.Code)
	}
	first := submitSecretRequest(rt, "live", `{"values":{"API_KEY":"hunter2"}}`)
	if first.Code != http.StatusNoContent || first.Body.Len() != 0 || secrets.saved["web/API_KEY"] != "hunter2" {
		t.Fatalf("first submit = %d %q", first.Code, first.Body.String())
	}
	for _, token := range []string{"live", "old", "none"} {
		if rec := submitSecretRequest(rt, token, `{"values":{"API_KEY":"again"}}`); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", token, rec.Code)
		}
	}
	if secrets.saved["web/API_KEY"] != "hunter2" {
		t.Fatal("a used link must not write again")
	}
}

func TestSecretRequesterIsEmailedWithoutValues(t *testing.T) {
	sender := newFakeEmailSender()
	rt, db := newTestRouterWithEmailSender(t, sender)
	if err := db.CreateUser(t.Context(), store.User{ID: "u_ask", Email: "ask@example.com", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	rt.notifySecretRequester(t.Context(), store.SecretRequest{App: "web", OwnerType: "token", OwnerID: "tok"}, "Secrets received")
	assertNoSend(t, sender.calls)
	rt.notifySecretRequester(t.Context(), store.SecretRequest{App: "web", OwnerType: "session", OwnerID: "u_ask"}, "Secrets received")
	if got := waitForSend(t, sender.calls); got.to != "ask@example.com" || !strings.Contains(got.body, "web") {
		t.Fatalf("mail = %+v", got)
	}
}

func TestSecretRequestLinkDiesWithTheRequester(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	secrets := fakeRequestSecrets{saved: map[string]string{}}
	rt.secrets = secrets
	able := []string{AbilityRead, AbilityWrite, AbilityWriteSensitive}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", able)
	attachTestPolicy(t, db, "deny-web", "Deny", "*", "app:web", store.PrincipalTypeUser, denied.ID)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	for name, owner := range map[string]string{"denied": denied.ID, "reader": reader.ID, "deleted": "user_gone"} {
		if err := db.CreateSecretRequest(ctx, store.SecretRequest{
			ID: name, TokenHash: hashShareToken(name), App: "web", Fields: []string{"API_KEY"},
			OwnerType: "session", OwnerID: owner, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		if rec := submitSecretRequest(rt, name, `{"values":{"API_KEY":"x"}}`); rec.Code != http.StatusNotFound {
			t.Errorf("%s requester = %d, want 404", name, rec.Code)
		}
	}
	if len(secrets.saved) != 0 {
		t.Fatalf("saved %v", secrets.saved)
	}
}

func TestSecretRequestRefusesReservedAppName(t *testing.T) {
	rt := &Router{secrets: fakeRequestSecrets{saved: map[string]string{}}}
	app := &store.DesiredService{Name: "vault"}
	if err := rt.saveRequestedSecrets(context.Background(), app, []string{"K"}, map[string]string{"K": "v"}); err == nil {
		t.Fatal("wrote into a reserved secrets scope")
	}
}
