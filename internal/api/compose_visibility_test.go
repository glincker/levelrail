package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// fullRowsOnly hides the name listing, forcing the full row path the narrow one replaced.
type fullRowsOnly struct{ AppGroupLister }

// The visible set must be the same whether members are read as names or as full rows.
func TestComposeVisibility_NameListingMatchesFullRows(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, id := range []string{"shop", "blog"} {
		if err := db.SaveApp(ctx, store.App{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []store.DesiredService{
		{Name: "shop-web", AppID: "shop", Image: "a:1", Port: 80},
		{Name: "shop-db", AppID: "shop", Image: "a:1", Port: 80},
		{Name: "blog", AppID: "blog", Image: "a:1", Port: 80},
		{Name: "blog-worker", AppID: "blog", Image: "a:1", Port: 80},
		{Name: "solo", Image: "a:1", Port: 80},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	// "shop" has no owner (member check path), "blog" is owned (shared members path).
	scope := &resourceScope{appOwner: map[string]*store.ResourceOwner{"blog": {TeamID: "t1"}}}
	apps := []string{"shop", "shop-web", "shop-db", "blog", "blog-worker", "solo", "ghost"}
	visible := func(denied string) map[string]bool {
		allow := func(name string) bool { return name != denied }
		canSee := rt.composeAwareRead(ctx, scope, allow, func(_, member string) bool { return allow(member) })
		out := map[string]bool{}
		for _, a := range apps {
			out[a] = canSee(a)
		}
		out["shared:blog"] = rt.otherMembersReadable(ctx, "blog", func(_, member string) bool { return allow(member) })
		return out
	}
	narrow := rt.appGroups
	for _, denied := range []string{"", "shop", "shop-db", "blog", "blog-worker", "solo", "ghost"} {
		rt.appGroups = narrow
		got := visible(denied)
		rt.appGroups = fullRowsOnly{narrow}
		want := visible(denied)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("denied %q: %s visible = %v, full rows say %v", denied, k, got[k], v)
			}
		}
		if denied == "shop-db" && got["shop"] {
			t.Error("a compose app with a hidden member must be hidden")
		}
		if denied == "" && (!got["shop"] || !got["blog"]) {
			t.Errorf("an unrestricted caller must see both stacks: %v", got)
		}
	}
}
