package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const hiddenOwnerApp = "vault-app"

func TestHiddenOwnerMessageNamesNoApp(t *testing.T) {
	taken := &store.ErrDomainTaken{Domain: "a.example.com", Owner: "secret-app"}
	got := classifyError(taken)
	if got == nil || strings.Contains(got.Message, "secret-app") || !strings.Contains(got.Message, "a.example.com") {
		t.Errorf("classified = %+v", got)
	}
	r := httptest.NewRequest("GET", "/", nil)
	if msg := (&Router{}).domainTakenMessage(r, &store.ErrDomainTaken{Domain: "a.example.com", Reason: store.DomainTakenByTeam}); strings.HasPrefix(msg, "store:") {
		t.Errorf("message keeps the package prefix: %q", msg)
	}
}

func seedDomainOwner(t *testing.T, db *store.DB, domains ...string) {
	t.Helper()
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: hiddenOwnerApp, Image: "img:v1", Port: 3000, Domains: domains}); err != nil {
		t.Fatal(err)
	}
}

// ownerBlindCookie is a user who may do everything short of root, except read the owning app.
func ownerBlindCookie(t *testing.T, rt *Router, db *store.DB) *http.Cookie {
	t.Helper()
	u := storeUserWithAbilitiesForTest(t, db, "blind@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy})
	attachTestPolicy(t, db, "hide-owner", "Deny", AbilityRead, "app:"+hiddenOwnerApp, store.PrincipalTypeUser, u.ID)
	return sessionCookieForTest(t, rt, u.ID)
}

func TestDomainTakenMessageNamesOnlyReadableOwners(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	root := loginTestSession(t, rt, db)
	seedDomainOwner(t, db, "a.example.com")
	blind := ownerBlindCookie(t, rt, db)
	taken := &store.ErrDomainTaken{Domain: "a.example.com", Owner: hiddenOwnerApp}
	for name, tc := range map[string]struct {
		req   *http.Request
		named bool
	}{
		"reader":    {authedRequest(t, root, http.MethodGet, "/", ""), true},
		"no read":   {authedRequest(t, blind, http.MethodGet, "/", ""), false},
		"no caller": {httptest.NewRequest(http.MethodGet, "/", nil), false},
	} {
		if msg := rt.domainTakenMessage(tc.req, taken); strings.Contains(msg, hiddenOwnerApp) != tc.named || !strings.Contains(msg, "a.example.com") {
			t.Errorf("%s: message = %q, want owner named = %v", name, msg, tc.named)
		}
	}
	if msg := domainTakenText(nil, taken); strings.Contains(msg, hiddenOwnerApp) {
		t.Errorf("work with no caller names the owner: %q", msg)
	}
	external := &store.ErrDomainTaken{Domain: "a.example.com", Owner: store.StandaloneDomainOwner}
	if msg := domainTakenText(nil, external); msg != external.Error() {
		t.Errorf("a standalone owner is no app, message = %q", msg)
	}
}

func TestDomainRoutesHideUnreadableOwner(t *testing.T) {
	t.Parallel()
	const standaloneBody = `{"domain":"held.example.com","target":"https://example.org"}`
	for name, tc := range map[string]struct {
		method, path, body string
		// status is 0 where the route reports the clash inside a normal answer.
		status int
	}{
		"redirects":           {http.MethodGet, "/api/v1/apps/web/domains/example.com/redirects", "", http.StatusOK},
		"canonical":           {http.MethodPost, "/api/v1/apps/web/domains/example.com/redirects/canonical", `{"preset":"www-to-apex"}`, http.StatusConflict},
		"standalone create":   {http.MethodPost, "/api/v1/domains/standalone", standaloneBody, 0},
		"standalone validate": {http.MethodPost, "/api/v1/domains/standalone/validate", standaloneBody, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db, root := newStandaloneRouter(t)
			seedAppWithDomains(t, db, "example.com")
			seedDomainOwner(t, db, "www.example.com", "held.example.com")
			blind := ownerBlindCookie(t, rt, db)
			rec := sdReq(t, rt, blind, tc.method, tc.path, tc.body)
			if strings.Contains(rec.Body.String(), hiddenOwnerApp) || !strings.Contains(rec.Body.String(), hiddenAppLabel) {
				t.Errorf("caller who cannot read the owner got %d %s", rec.Code, rec.Body.String())
			}
			if tc.status != 0 && rec.Code != tc.status {
				t.Errorf("status = %d, want %d", rec.Code, tc.status)
			}
			if rec := sdReq(t, rt, root, tc.method, tc.path, tc.body); !strings.Contains(rec.Body.String(), hiddenOwnerApp) {
				t.Errorf("caller who can read the owner got %d %s, want it named", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRestoreHidesUnreadableDomainOwner(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRouter(discardLogger(), testBrand(), db, WithSecretSetter(secrets.NewManager(db, mk)))
	root := loginTestSession(t, rt, db)
	seedDomainOwner(t, db, "shop.example.com")
	blind := ownerBlindCookie(t, rt, db)
	if err := db.AddRecentlyDeleted(t.Context(), store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web",
		Snapshot: `{"Name":"web","Image":"img:v1","Port":3000,"Domains":["shop.example.com"]}`, DeletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		cookie *http.Cookie
		named  bool
	}{"no read": {blind, false}, "reader": {root, true}} {
		rec := apiDo(t, rt, tc.cookie, http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`)
		if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), hiddenOwnerApp) != tc.named {
			t.Errorf("%s: restore = %d %s, want 409 with owner named = %v", name, rec.Code, rec.Body.String(), tc.named)
		}
	}
}

func TestImportsHideUnreadableDomainOwner(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedDomainOwner(t, db, "shop.example.com")
	everything := func(string) bool { return true }
	doc := map[string][]byte{"d.yaml": []byte("version: 1\nkind: Domain\nmetadata: {name: shop.example.com}\nspec: {app: other}\n")}
	for name, tc := range map[string]struct {
		app    string
		canSee func(string) bool
		named  bool
	}{"no caller": {"hidden", nil, false}, "reader": {"shown", everything, true}} {
		warnings, err := (&importApplier{rt: rt, canSeeApp: tc.canSee}).CreateApp(t.Context(),
			platformimport.AppPlan{Name: tc.app, Image: "nginx:1", Port: 80, Replicas: 1, Domains: []string{"shop.example.com"}})
		got := strings.Join(warnings, "\n")
		if err != nil || !strings.Contains(got, "domains were not attached") || strings.Contains(got, hiddenOwnerApp) != tc.named {
			t.Errorf("%s: platform import warnings = %q, %v, want owner named = %v", name, got, err, tc.named)
		}
		pl := &projectImportPlan{}
		if err := rt.importGateConflicts(t.Context(), doc, pl, tc.canSee); err != nil || len(pl.Conflicts) != 1 {
			t.Fatalf("%s: conflicts = %+v, %v", name, pl.Conflicts, err)
		}
		if strings.Contains(pl.Conflicts[0].Detail, hiddenOwnerApp) != tc.named {
			t.Errorf("%s: project import conflict = %q, want owner named = %v", name, pl.Conflicts[0].Detail, tc.named)
		}
	}

	seedApp(t, db, "moved")
	err := rt.enableAppImportRouting(t.Context(), db,
		&store.AppImportItem{TargetName: "moved", State: store.AppImportVerified, Domains: []string{"shop.example.com"}}, routeAppImportRequest{})
	if err == nil || strings.Contains(err.Error(), hiddenOwnerApp) || !strings.Contains(err.Error(), "shop.example.com") {
		t.Errorf("cutover error = %v, want the domain and no owner", err)
	}
}
