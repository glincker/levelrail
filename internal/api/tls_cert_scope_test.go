package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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

func denyAppForCaller(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie, app, tag string) {
	t.Helper()
	ctx := context.Background()
	_, uid, _, _ := rt.currentActor(authedRequest(t, cookie, http.MethodGet, "/", ""))
	doc := `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:` + app + `"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_" + tag, Name: tag, Document: doc}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_"+tag, "pol_"+tag, store.PrincipalTypeUser, uid); err != nil {
		t.Fatal(err)
	}
}

func TestTLSCalendarCreatorTokenMustBeLive(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok-cal", Name: "cal", TokenHash: hashToken("tok-cal-plain"), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	row := store.TLSCalendarToken{ID: "cal_x", CreatedBy: "tok-cal"}
	if !rt.tlsCalendarCreatorValid(ctx, row) {
		t.Fatal("live root token creator refused")
	}
	if err := db.RevokeAPIToken(ctx, "tok-cal"); err != nil {
		t.Fatal(err)
	}
	if rt.tlsCalendarCreatorValid(ctx, row) {
		t.Fatal("revoked token creator still accepted")
	}
}

func TestTLSLibraryUploadAndReplaceHonourDeniedAppSANs(t *testing.T) {
	f := newTLSExportFixture(t)
	now := time.Now()
	otherCert, otherKey := genLibraryPair(t, []string{"other.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	rec := tlsLibraryDo(t, f.rt, f.cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": otherCert, "key": otherKey}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add other = %d %s", rec.Code, rec.Body.String())
	}
	var other tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &other)
	denyAppForCaller(t, f.rt, f.db, f.cookie, "web", "deny_san")

	cert, key := genLibraryPair(t, []string{"app.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	body := libraryBody(t, map[string]any{"cert": cert, "key": key})
	if rec := tlsLibraryDo(t, f.rt, f.cookie, http.MethodPost, "/api/v1/tls/library", body); rec.Code != http.StatusNotFound {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	if rec := tlsLibraryDo(t, f.rt, f.cookie, http.MethodPut, "/api/v1/tls/library/"+other.ID, body); rec.Code != http.StatusNotFound {
		t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
	}
}

func TestTLSExportDomainChecksEveryOwnerOfHost(t *testing.T) {
	owners := map[string][]string{"a.example.com": {"web", "shared"}, "b.example.com": {"other"}}
	got := tlsHostApps(owners, []string{"a.example.com", "*.example.com"})
	if len(got) != 3 {
		t.Fatalf("apps = %v, want web, shared and other", got)
	}

	f := newTLSExportFixture(t)
	if err := f.db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "other", Image: "img:v1", Port: 8080, Domains: []string{"other.example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	denyAppForCaller(t, f.rt, f.db, f.cookie, "other", "deny_other")
	body := map[string]any{"source": map[string]any{"kind": "domain", "app": "web", "host": "other.example.com"}, "format": "pem-bundle"}
	if rec := f.post(t, body); rec.Code != http.StatusNotFound {
		t.Fatalf("domain export = %d %s", rec.Code, rec.Body.String())
	}
}
