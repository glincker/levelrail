package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionReclaimLimit(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	const limit = int64(128 << 20)
	applied := time.Now().Add(-time.Hour)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: limit}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSqueezeLimit(ctx, store.SqueezeLimit{AppName: "web", PreviousMemory: 512 << 20, AppliedMemory: limit, AppliedAt: applied}); err != nil {
		t.Fatal(err)
	}
	oom := func(at time.Time) {
		if err := db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: "web", Container: "web", At: at, OOMKilled: true}, 10); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	oom(applied.Add(-time.Minute))
	if got := rt.reclaimLimitAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("OOM before apply raised %+v", got)
	}
	oom(applied.Add(time.Minute))
	items := rt.reclaimLimitAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "web" || items[0].Link != "/nodes" {
		t.Fatalf("items = %+v, want one for web", items)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.reclaimLimitAttentionItems(deniedReq, []string{AbilityRead}); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}
}
