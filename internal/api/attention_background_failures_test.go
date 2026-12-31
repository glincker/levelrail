package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSleepScheduleAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedComposeApp(t, db)
	if err := db.CreateSleepSchedule(ctx, store.SleepSchedule{ID: "slp_1", Name: "nights", Timezone: "UTC", SleepCron: "0 20 * * *",
		Apps: []string{"shop"}, Enabled: true, Created: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-shop", "Deny", AbilityRead, "app:shop", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")

	for _, tc := range []struct {
		result string
		want   int
	}{
		{"sleep refused: the creator is gone", 1},
		{"wake failed: https://u:hunter2@host.example/x", 1},
		{"sleep: shop skipped (already_stopped)", 0},
		{"sleep: shop done", 0},
		{"wake failed: shop failed (start_failed)", 1},
		{"run now: wake failed: shop failed (start_failed)", 1},
		{"run now: wake: shop done", 0},
		{"wake: wake failed: done", 0},
	} {
		if err := db.SetSleepScheduleResult(ctx, "slp_1", "2026-12-02T20:00:00Z", tc.result); err != nil {
			t.Fatal(err)
		}
		items := rt.sleepScheduleAttentionItems(r, []string{AbilityRead})
		if len(items) != tc.want {
			t.Fatalf("%q: items = %+v, want %d", tc.result, items, tc.want)
		}
		if tc.want == 1 && strings.Contains(items[0].Detail, "hunter2") {
			t.Fatalf("credential leaked: %q", items[0].Detail)
		}
		if got := rt.sleepScheduleAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
			t.Fatalf("%q: hidden schedule listed: %+v", tc.result, got)
		}
	}
}

func TestComposeUpdateAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedComposeApp(t, db)
	policy := store.ComposeUpdatePolicy{AppID: "shop", Auto: true}
	if err := db.SetComposeUpdatePolicy(ctx, policy); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	record := func(result string) {
		t.Helper()
		if err := db.RecordComposeUpdateRun(ctx, "shop", result, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	record("failed: pull: denied")
	if got := rt.composeUpdateAttentionItems(r, []string{AbilityRead}); len(got) != 1 || got[0].Link != "/apps/shop" {
		t.Fatalf("items = %+v, want one for shop", got)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-shop", "Deny", AbilityRead, "app:shop", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.composeUpdateAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden app listed: %+v", got)
	}

	policy.Auto = false
	if err := db.SetComposeUpdatePolicy(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if got := rt.composeUpdateAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items while off = %+v", got)
	}
}

func TestBucketWebhookAttention(t *testing.T) {
	e, d := newBucketEnv(t)
	ctx := context.Background()
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"uploads","target_id":"`+d.ID+`","app_name":"web"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bucket: %d %s", rec.Code, rec.Body)
	}
	buckets, err := e.db.ListStorageBuckets(ctx)
	if err != nil || len(buckets) != 1 {
		t.Fatalf("buckets = %+v, %v", buckets, err)
	}
	if err := e.db.CreateBucketWebhook(ctx, store.BucketWebhook{ID: "bwh_1", BucketID: buckets[0].ID,
		URL: credentialURL("u", "hooks.example/path?token=abc"), SecretPlain: "whsec"}, 5); err != nil {
		t.Fatal(err)
	}
	deliver := func(id, state string, at time.Time) {
		t.Helper()
		del := store.BucketWebhookDelivery{ID: id, WebhookID: "bwh_1", EventID: id, EventType: "object.created", Payload: "{}",
			State: store.WebhookPending, NextAttemptAt: at, CreatedAt: at}
		if _, err := e.db.AddBucketWebhookDelivery(ctx, del); err != nil {
			t.Fatal(err)
		}
		del.State = state
		if err := e.db.RecordBucketWebhookAttempt(ctx, del, 10); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, e.cookie, http.MethodGet, "/api/v1/attention/feed", "")
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	deliver("del_1", store.WebhookFailed, start)
	items := e.rt.bucketWebhookAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "uploads" || items[0].Params["host"] != "hooks.example" {
		t.Fatalf("items = %+v, want one for uploads", items)
	}
	for _, leak := range []string{"hunter2", "token=abc", "/path", "whsec"} {
		if strings.Contains(items[0].Detail+items[0].Title+items[0].Command+items[0].Link, leak) {
			t.Fatalf("%q leaked: %+v", leak, items[0])
		}
	}
	denied := storeUserWithAbilitiesForTest(t, e.db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, e.db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, e.rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := e.rt.bucketWebhookAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden bucket listed: %+v", got)
	}

	deliver("del_2", store.WebhookDelivered, start.Add(time.Minute))
	if got := e.rt.bucketWebhookAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after delivery = %+v", got)
	}
}

func TestAutoPromoteAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, name := range []string{"shop", "shop-prod"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1.27"}); err != nil {
			t.Fatal(err)
		}
	}
	saved := store.AppAutoPromote{AppName: "shop", TargetApp: "shop-prod", Enabled: true}
	if err := db.SaveAppAutoPromote(ctx, saved); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	result := func(res string) {
		t.Helper()
		saved.LastResult, saved.LastDetail, saved.LastTarget = res, "gate refused", "shop-prod"
		if err := db.SetAppAutoPromoteResult(ctx, saved); err != nil {
			t.Fatal(err)
		}
	}

	result(autoPromoteResultFailed)
	got := rt.autoPromoteAttentionItems(r, []string{AbilityRead})
	if len(got) != 1 || got[0].Detail != "gate refused" || got[0].Link != "/apps/shop" {
		t.Fatalf("items = %+v, want one for shop", got)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-shop", "Deny", AbilityRead, "app:shop", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.autoPromoteAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden app listed: %+v", got)
	}

	partial := storeUserWithAbilitiesForTest(t, db, "partial@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-prod", "Deny", AbilityRead, "app:shop-prod", store.PrincipalTypeUser, partial.ID)
	limited := authedRequest(t, sessionCookieForTest(t, rt, partial.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.autoPromoteAttentionItems(limited, []string{AbilityRead}); len(got) != 1 || strings.Contains(got[0].Detail, "gate refused") {
		t.Fatalf("items without read on the target = %+v, want one with no reason", got)
	}

	// Moved to another target: the stored failure is about shop-prod, not the new one.
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-eu", Image: "nginx:1.27"}); err != nil {
		t.Fatal(err)
	}
	moved := saved
	moved.TargetApp = "shop-eu"
	if err := db.SaveAppAutoPromote(ctx, moved); err != nil {
		t.Fatal(err)
	}
	for _, req := range []*http.Request{r, limited} {
		if got := rt.autoPromoteAttentionItems(req, []string{AbilityRead}); len(got) != 0 {
			t.Fatalf("failure of an earlier target listed: %+v", got)
		}
	}
	if err := db.SaveAppAutoPromote(ctx, saved); err != nil {
		t.Fatal(err)
	}

	result("success")
	if got := rt.autoPromoteAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after success = %+v", got)
	}
}
