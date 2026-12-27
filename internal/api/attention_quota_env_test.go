package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/store"
)

func TestQuotaAttentionCoversEnvironments(t *testing.T) {
	rt, db, _, proj := quotaFixture(t)
	ctx := context.Background()
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_q", ProjectID: proj, Name: "staging", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", proj); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_q"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetQuota(ctx, quota.ScopeEnvironment, "env_q", quota.Amounts{Apps: 1}); err != nil {
		t.Fatal(err)
	}

	items := rt.quotaAttentionItems(asInstanceCaller(httptest.NewRequest(http.MethodGet, "/", nil)), []string{AbilityRoot})
	if len(items) != 1 || items[0].Kind != attention.KindQuotaNearLimit || items[0].Link != "/projects/"+proj+"/environments/env_q" {
		t.Fatalf("items = %+v, want one environment quota item linking to the environment", items)
	}
}
