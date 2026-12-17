package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestTLSExportLibraryKeyHonoursDeniedApp(t *testing.T) {
	f := newTLSExportFixture(t)
	body := map[string]any{"source": f.libSource(), "format": "pem-bundle", "include_key": true, "confirm_private_key": true}
	if rec := f.post(t, body); rec.Code != http.StatusOK {
		t.Fatalf("unrestricted = %d %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	_, uid, _, _ := f.rt.currentActor(authedRequest(t, f.cookie, http.MethodGet, "/", ""))
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_deny_lib", Name: "deny-lib", Document: `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_deny_lib", "pol_deny_lib", store.PrincipalTypeUser, uid); err != nil {
		t.Fatal(err)
	}
	if rec := f.post(t, body); rec.Code != http.StatusNotFound {
		t.Fatalf("restricted = %d %s", rec.Code, rec.Body.String())
	}
}

func TestTLSLibraryDeleteHonoursDeniedApp(t *testing.T) {
	f := newTLSExportFixture(t)
	ctx := context.Background()
	_, uid, _, _ := f.rt.currentActor(authedRequest(t, f.cookie, http.MethodGet, "/", ""))
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_deny_del", Name: "deny-del", Document: `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_deny_del", "pol_deny_del", store.PrincipalTypeUser, uid); err != nil {
		t.Fatal(err)
	}
	rec := tlsLibraryDo(t, f.rt, f.cookie, http.MethodDelete, "/api/v1/tls/library/"+f.libID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
}

func TestTLSCalendarFeedEndsWhenCreatorIsRemoved(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/tls/calendar/tokens", `{"name":"cal","scope":"counts"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created tlsCalendarTokenCreated
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	feed := func() int {
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/hooks/tls-calendar/"+created.Token, nil))
		return w.Code
	}
	if got := feed(); got != http.StatusOK {
		t.Fatalf("feed before = %d", got)
	}
	_, uid, _, _ := rt.currentActor(authedRequest(t, cookie, http.MethodGet, "/", ""))
	if err := db.DeleteUser(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if got := feed(); got != http.StatusNotFound {
		t.Fatalf("feed after = %d", got)
	}
}

func TestRegistryCredentialRejectsEmptyHost(t *testing.T) {
	for _, host := range []string{"https:///", "/path"} {
		err := validateCreateRegistryCredentialRequest(createRegistryCredentialRequest{Name: "n", RegistryHost: host, Username: "u", Password: "p"})
		if err == nil {
			t.Fatalf("create accepted host %q", host)
		}
		err = validateUpdateRegistryCredentialRequest(updateRegistryCredentialRequest{Name: "n", RegistryHost: host, Username: "u"})
		if err == nil {
			t.Fatalf("update accepted host %q", host)
		}
	}
}
