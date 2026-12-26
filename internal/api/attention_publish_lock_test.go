package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPublishLockAttention(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublishLocks(db))
	ctx := t.Context()
	now := time.Now().UTC()
	for _, app := range []string{"web", "shop", "idle"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetPublishLock(ctx, store.PublishLock{ServiceName: app, LockedBy: "x", LockedAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	for id, app := range map[string]string{"d1": "web", "d2": "shop"} {
		if err := db.SaveHeldBuild(ctx, id, store.DesiredService{Name: app}, now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
	req.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "shop"))

	items := rt.publishLockAttentionItems(req, []string{AbilityRead}, now)
	if len(items) != 1 || items[0].Link != "/apps/web" || items[0].Params["count"] != "1" {
		t.Fatalf("items = %+v, want only the visible app with a held build", items)
	}
	if got := rt.publishLockAttentionItems(req, nil, now); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}
}
