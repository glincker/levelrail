package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestRetentionRemovedAttention_NewestPerResourceTheCallerMayRead(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	ctx := context.Background()
	bootstrapTestAdmin(t, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, n := range []struct {
		notice backup.PruneNotice
		at     time.Time
	}{
		{backup.PruneNotice{Database: "main", Count: 40, Keep: 7}, now.Add(-time.Hour)},
		{backup.PruneNotice{Database: "main", Count: 90, Keep: 7}, now.Add(-2 * time.Hour)},
		{backup.PruneNotice{App: "web", Volume: "data", Count: 12, Daily: 7}, now.Add(-time.Hour)},
		{backup.PruneNotice{App: "web", Volume: "old", Count: 50, Keep: 1}, now.AddDate(0, 0, -30)},
	} {
		entry, err := n.notice.AuditEntry(n.at)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveAuditEntry(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]string{
		"reader": seedMatrixToken(t, db, "reader", []string{AbilityRead}),
		"denied": seedMatrixToken(t, db, "denied", []string{AbilityRead}),
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_hide", Name: "hide", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["database:main","app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_hide", "pol_hide", store.PrincipalTypeToken, "denied"); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string][]string{
		"reader": {
			"Retention removed 12 old backups of web/data | /apps/web/volumes",
			"Retention removed 40 old backups of main | /databases/main",
		},
		"denied": nil,
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
		bearer(tokens[who])(req)
		var got []string
		for _, it := range fetchFeed(t, rt, req) {
			if it.Kind != attention.KindBackupRetentionRemoved {
				continue
			}
			if it.Severity != attention.Info {
				t.Errorf("severity = %q, want info", it.Severity)
			}
			got = append(got, it.Title+" | "+it.Link)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s sees %q, want %q", who, got, want)
		}
	}
}
