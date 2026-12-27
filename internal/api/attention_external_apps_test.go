package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionExternalApps(t *testing.T) {
	rt, db, fake, _ := newExternalAppRouter(t)
	for _, name := range []string{"blog", "gone"} {
		if err := db.PutExternalApp(t.Context(), store.ExternalApp{Name: name, ComposeProject: name, Record: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	admin := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, (*teamScope)(nil)))
	root := []string{AbilityRoot}

	for i := range fake.states {
		fake.states[i].Running = true
	}
	items := rt.externalAppAttentionItems(admin, root)
	if len(items) != 1 || items[0].Kind != attention.KindExternalAppDown || items[0].Params["status"] != externalMissing || items[0].Link != "/external-apps/gone" {
		t.Fatalf("items = %+v", items)
	}

	fake.states[0].Running = false
	if got := rt.externalAppAttentionItems(admin, root); len(got) != 2 {
		t.Fatalf("partial items = %+v", got)
	}

	if got := rt.externalAppAttentionItems(admin, []string{AbilityRead}); got != nil {
		t.Fatalf("reader saw %+v", got)
	}
	team := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, &teamScope{roles: map[string]string{"t1": "admin"}}))
	if got := rt.externalAppAttentionItems(team, root); got != nil {
		t.Fatalf("team caller saw %+v", got)
	}
}
