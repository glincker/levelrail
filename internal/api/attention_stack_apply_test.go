package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionStackApply(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	if code, _ := stackApply(t, rt, cookie, stackTestDocs("ghcr.io/acme/web:1.2.3"), nil); code != http.StatusOK {
		t.Fatalf("apply = %d", code)
	}
	stacks, err := db.ListStacks(t.Context())
	if err != nil || len(stacks) != 1 {
		t.Fatalf("stacks = %v %v", stacks, err)
	}
	id := stacks[0].ID
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")
	read := []string{AbilityRead}

	finish := func(status, result string) {
		rev, err := db.AppendStackRevision(t.Context(), store.NewStackRevision{StackID: id}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SetStackRevisionStatus(t.Context(), id, rev.Number, status, []byte(result), time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	finish(store.StackRevPartial, `{"results":[{"kind":"App","name":"api","status":"failed","error":"hidden-text"}]}`)
	items := rt.stackApplyAttentionItems(req, read)
	if len(items) != 1 || items[0].Kind != attention.KindStackApplyFailed || items[0].Link != "/settings/stacks?stack=shop-prod&rev="+items[0].Params["revision"] {
		t.Fatalf("partial items = %+v", items)
	}
	assertNoText(t, items, "hidden-text")

	finish(store.StackRevFailed, `{"error":"rejected","rejected_by":"grace"}`)
	if got := rt.stackApplyAttentionItems(req, read); got != nil {
		t.Fatalf("rejected revision listed: %+v", got)
	}

	finish(store.StackRevFailed, string(expiredResult()))
	if got := rt.stackApplyAttentionItems(req, read); got != nil {
		t.Fatalf("expired approval listed: %+v", got)
	}

	finish(store.StackRevFailed, `{"error":"lease lost"}`)
	if got := rt.stackApplyAttentionItems(req, read); len(got) != 1 {
		t.Fatalf("failed revision items = %+v", got)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "reader@example.com", read)
	attachTestPolicy(t, db, "deny-stack", "Deny", AbilityRead, "stack:shop-prod", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.stackApplyAttentionItems(deniedReq, read); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}
}
