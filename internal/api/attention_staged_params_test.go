package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionStagedParams(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StageDatabaseEngineParams(ctx, "pg", map[string]string{"work_mem": "9999kB"}, "someone", nil); err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	// Staging stamps the current time, so the clock moves forward instead.
	if got := rt.stagedParamsAttentionItems(req, []string{AbilityRead}, time.Now()); got != nil {
		t.Fatalf("fresh change raised %+v", got)
	}
	later := time.Now().Add(30 * 24 * time.Hour)
	items := rt.stagedParamsAttentionItems(req, []string{AbilityRead}, later)
	if len(items) != 1 || items[0].Subject != "pg" || items[0].Link != "/databases/pg/overview#parameters" {
		t.Fatalf("items = %+v, want one for pg", items)
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "9999") || strings.Contains(string(raw), "someone") {
		t.Fatalf("item carries staged content: %s", raw)
	}
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "hide-pg", "Deny", AbilityRead, "database:pg", store.PrincipalTypeUser, denied.ID)
	deniedReq := authedRequest(t, sessionCookieForTest(t, rt, denied.ID), http.MethodGet, "/api/v1/attention/feed", "")
	if got := rt.stagedParamsAttentionItems(deniedReq, []string{AbilityRead}, later); got != nil {
		t.Fatalf("denied caller saw %+v", got)
	}
}
