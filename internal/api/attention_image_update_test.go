package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestImageUpdateAttention_FailedCheckClearsOnNextGoodOne(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"web", "off"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetImageAutoUpdate(ctx, name, name == "web"); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordImageAutoUpdateCheck(ctx, name, "check failed: registry unreachable", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.imageUpdateAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "web" {
		t.Fatalf("items = %+v, want only the enabled app", items)
	}
	if err := db.RecordImageAutoUpdateCheck(ctx, "web", imageUpdateUpToDate, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := rt.imageUpdateAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a good check = %+v", got)
	}
}
