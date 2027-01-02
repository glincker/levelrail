package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/ddns"
	"github.com/glincker/levelrail/internal/store"
)

func TestBucketExpiryAttention(t *testing.T) {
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
	id := buckets[0].ID
	rule := store.BucketLifecycleRule{ID: "blr_1", Prefix: "tmp/", ExpireAfterDays: 1, Enabled: true}
	save := func() {
		t.Helper()
		if err := e.db.ReplaceBucketLifecycleRules(ctx, id, []store.BucketLifecycleRule{rule}); err != nil {
			t.Fatal(err)
		}
	}
	run := func(runErr string) {
		t.Helper()
		if err := e.db.RecordBucketLifecycleRun(ctx, id, rule.ID, 0, runErr, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, e.cookie, http.MethodGet, "/api/v1/attention/feed", "")
	save()

	run("list objects: password=hunter2")
	items := e.rt.bucketExpiryAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "uploads" || items[0].ID != attention.KindBucketExpiryFailing+":"+id {
		t.Fatalf("items = %+v, want one for uploads", items)
	}
	if strings.Contains(items[0].Detail, "hunter2") {
		t.Fatalf("credential leaked: %q", items[0].Detail)
	}

	denied := storeUserWithAbilitiesForTest(t, e.db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, e.db, "hide-web", "Deny", AbilityRead, "app:web", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, e.rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := e.rt.bucketExpiryAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden bucket listed: %+v", got)
	}

	run("")
	if got := e.rt.bucketExpiryAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after a clean run = %+v", got)
	}

	run("boom")
	rule.Enabled = false
	save()
	if got := e.rt.bucketExpiryAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("disabled rule listed: %+v", got)
	}
}

func TestPipelineSyncAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedComposeApp(t, db)
	rt.SetPipelineSync(nil, db)
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "shop", RepoURL: "https://git.example/shop.git", Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	record := func(lastError string) {
		t.Helper()
		if err := db.SavePipelineSync(ctx, store.PipelineSync{AppName: "shop", LastError: lastError}); err != nil {
			t.Fatal(err)
		}
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	record("parse ci.yml: bad step")
	got := rt.pipelineSyncAttentionItems(r, []string{AbilityRead})
	if len(got) != 1 || got[0].Subject != "shop" || got[0].Link != "/apps/shop" {
		t.Fatalf("items = %+v, want one for shop", got)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-shop", "Deny", AbilityRead, "app:shop", store.PrincipalTypeUser, denied.ID)
	hidden := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.pipelineSyncAttentionItems(hidden, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("hidden app listed: %+v", got)
	}

	record("")
	if got := rt.pipelineSyncAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after a clean sync = %+v", got)
	}

	record("boom")
	if err := db.DeleteGitSource(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if got := rt.pipelineSyncAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("disconnected repo listed: %+v", got)
	}
}

type fakeDDNSStatus ddns.StatusView

func (f fakeDDNSStatus) Status() ddns.StatusView { return ddns.StatusView(f) }

func TestDDNSAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	r := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, (*teamScope)(nil)))
	admin := []string{AbilityRead, AbilityRoot}
	failing := fakeDDNSStatus{AlertActive: true, LastError: "update: token=hunter2"}

	got := rt.ddnsStatusItems(r, admin, failing)
	if len(got) != 1 || got[0].Kind != attention.KindDDNSFailing || strings.Contains(got[0].Detail, "hunter2") {
		t.Fatalf("items = %+v, want one redacted item", got)
	}
	if got := rt.ddnsStatusItems(r, []string{AbilityRead}, failing); len(got) != 0 {
		t.Fatalf("non admin saw: %+v", got)
	}
	// A single failure below the alert threshold, or a recovery, is silent.
	if got := rt.ddnsStatusItems(r, admin, fakeDDNSStatus{LastError: "once", Failures: 1}); len(got) != 0 {
		t.Fatalf("items without an alert = %+v", got)
	}
	if got := rt.ddnsAttentionItems(r, admin); len(got) != 0 {
		t.Fatalf("items without a manager = %+v", got)
	}
}
