package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func assertNoText(t *testing.T, items []attention.Item, banned ...string) {
	t.Helper()
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range banned {
		if strings.Contains(string(raw), b) {
			t.Fatalf("item carries %q: %s", b, raw)
		}
	}
}

func TestAttentionStackSyncAndApproval(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	if code, _ := stackApply(t, rt, cookie, stackTestDocs("ghcr.io/acme/web:1.2.3"), nil); code != http.StatusOK {
		t.Fatalf("apply = %d", code)
	}
	stacks, err := db.ListStacks(t.Context())
	if err != nil || len(stacks) != 1 {
		t.Fatalf("stacks = %v %v", stacks, err)
	}
	id := stacks[0].ID
	if err := db.PutStackSyncConfig(t.Context(), id, store.StackSyncConfig{RepoURL: "https://github.com/org/secret-repo.git", Branch: "main", Path: "infra", Enabled: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	setStatus := func(st store.StackSyncStatus) {
		st.CheckedAt = time.Now()
		if err := db.SetStackSyncStatus(t.Context(), id, st); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")
	read := []string{AbilityRead}

	setStatus(store.StackSyncStatus{Code: "sync_plan_failed", Detail: "infra/secret.yaml:3"})
	items := rt.stackSyncAttentionItems(req, read)
	if len(items) != 1 || items[0].Kind != kindStackSyncFailed || items[0].Link != "/settings/stacks?stack=shop-prod" {
		t.Fatalf("failed sync items = %+v", items)
	}
	assertNoText(t, items, "secret-repo", "secret.yaml")

	setStatus(store.StackSyncStatus{Pending: true, Counts: map[string]int{"update": 2}})
	if items = rt.stackSyncAttentionItems(req, read); len(items) != 1 || items[0].Kind != kindStackSyncPending {
		t.Fatalf("pending sync items = %+v", items)
	}
	setStatus(store.StackSyncStatus{})
	if got := rt.stackSyncAttentionItems(req, read); got != nil {
		t.Fatalf("good check did not clear: %+v", got)
	}

	rev, err := db.AppendStackRevision(t.Context(), store.NewStackRevision{StackID: id, Status: store.StackRevPendingApproval}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	items = rt.stackApprovalAttentionItems(req, read, time.Now())
	if len(items) != 1 || items[0].Kind != kindStackApproval || items[0].Params["revision"] == "" {
		t.Fatalf("approval items = %+v", items)
	}
	if got := rt.stackApprovalAttentionItems(req, read, rev.CreatedAt.Add(rt.stackApprovalTTL(t.Context()))); got != nil {
		t.Fatalf("expired request still listed: %+v", got)
	}

	setStatus(store.StackSyncStatus{Code: "sync_plan_failed"})
	denied := storeUserWithAbilitiesForTest(t, db, "reader@example.com", read)
	attachTestPolicy(t, db, "deny-stack", "Deny", AbilityRead, "stack:shop-prod", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.stackSyncAttentionItems(deniedReq, read); got != nil {
		t.Fatalf("denied caller saw sync %+v", got)
	}
	if got := rt.stackApprovalAttentionItems(deniedReq, read, time.Now()); got != nil {
		t.Fatalf("denied caller saw approval %+v", got)
	}
}
