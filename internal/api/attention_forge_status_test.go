package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestForgeStatusAttention_RaiseAndClearOnSuccess(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	record := func(errText string, at time.Time) {
		t.Helper()
		if err := db.RecordForgeStatusReport(ctx, store.ForgeStatusReport{AppName: "web", SHA: "abc", State: "success", Error: errText, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().Add(-time.Hour)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	record("403 missing permission", start)
	if got := rt.forgeStatusAttentionItems(req, []string{AbilityRoot}); len(got) != 0 {
		t.Fatalf("one failure = %+v", got)
	}
	record("403 missing permission", start.Add(time.Minute))
	record("403 missing permission", start.Add(2*time.Minute))
	items := rt.forgeStatusAttentionItems(req, []string{AbilityRoot})
	if len(items) != 1 || items[0].Subject != "web" || !strings.Contains(items[0].Detail, "missing permission") {
		t.Fatalf("items = %+v", items)
	}
	record("", start.Add(3*time.Minute))
	if got := rt.forgeStatusAttentionItems(req, []string{AbilityRoot}); len(got) != 0 {
		t.Fatalf("after a success = %+v", got)
	}
}
