package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/domainmove"
	"github.com/glincker/levelrail/internal/store"
)

// hideOwnerFromAdmin denies the logged in admin read on the owning app, keeping its root ability.
func hideOwnerFromAdmin(t *testing.T, db *store.DB) {
	t.Helper()
	user, err := db.GetUserByEmail(t.Context(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	attachTestPolicy(t, db, "hide-owner", "Deny", AbilityRead, "app:"+hiddenOwnerApp, store.PrincipalTypeUser, user.ID)
}

func TestWWWApplyHidesUnreadableOwner(t *testing.T) {
	for name, named := range map[string]bool{"reader": true, "no read": false} {
		t.Run(name, func(t *testing.T) {
			mgr := &fakeDNSManager{}
			rt, cookie := wwwApplyRouter(t, mgr)
			db, ok := rt.apps.(*store.DB)
			if !ok {
				t.Fatal("app store is not the sqlite store")
			}
			seedDomainOwner(t, db, "www.far.example.com")
			if !named {
				hideOwnerFromAdmin(t, db)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, wwwApplyPath, `{"mode":"both","confirm":true}`))
			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, "belongs to") {
				t.Fatalf("apply = %d %s", rec.Code, body)
			}
			if strings.Contains(body, hiddenOwnerApp) != named || strings.Contains(body, hiddenAppLabel) == named {
				t.Errorf("body = %s, want owner named = %v", body, named)
			}
		})
	}
}

func TestPlanDomainMoveNeverNamesAnUnreadableOwner(t *testing.T) {
	rt, db, cookie := moveTestRouter(t,
		store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}},
		store.DesiredService{Name: hiddenOwnerApp, Image: "img:v1", Port: 80, Domains: []string{"vault.old.com", "app.new.io"}},
	)
	hideOwnerFromAdmin(t, db)
	rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/plan", `{"from":"old.com","to":"new.io"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), hiddenOwnerApp) || strings.Contains(rec.Body.String(), "vault.old.com") {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"hidden_apps":1`, domainmove.ReasonNewTaken} {
		if !strings.Contains(strings.ReplaceAll(rec.Body.String(), `": `, `":`), want) {
			t.Errorf("plan lacks %q: %s", want, rec.Body.String())
		}
	}
}
