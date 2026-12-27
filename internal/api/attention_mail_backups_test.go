package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestMailBackupAttention(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveMailBackupSchedule(ctx, store.MailBackupSchedule{App: "post", Enabled: true, Cron: "0 3 * * *", Keep: 3}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")

	if err := db.FinishMailBackupRun(ctx, "post", store.MailBackupRunFailed, "raw driver output"); err != nil {
		t.Fatal(err)
	}
	items := rt.mailBackupAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "post" || items[0].Params["source"] != "mail" {
		t.Fatalf("items = %+v, want one for post", items)
	}
	if strings.Contains(items[0].Detail, "driver output") {
		t.Fatalf("driver output leaked: %q", items[0].Detail)
	}
	if got := rt.mailBackupAttentionItems(r, nil); len(got) != 0 {
		t.Fatalf("no read ability = %+v", got)
	}

	if err := db.FinishMailBackupRun(ctx, "post", store.MailBackupRunSucceeded, ""); err != nil {
		t.Fatal(err)
	}
	if got := rt.mailBackupAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("items after success = %+v", got)
	}
}
