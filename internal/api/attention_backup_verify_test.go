package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionFeed_FailedBackupVerification(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ctx := context.Background()
	target := seedBackupTargetForAPI(t, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	backup := func(id string, age time.Duration, check string) {
		t.Helper()
		at := time.Now().Add(-age).UTC().Format(time.RFC3339)
		if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: "main", TargetID: target.ID, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, id, store.BackupStatusSucceeded, 1, "sum", "", at); err != nil {
			t.Fatal(err)
		}
		if err := db.StartBackupVerification(ctx, store.BackupVerification{ID: "v-" + id, BackupHistoryID: id, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupVerification(ctx, "v-"+id, check, false, false, false, 0, "checksum mismatch", at); err != nil {
			t.Fatal(err)
		}
	}
	details := func() []string {
		var out []string
		for _, it := range fetchFeed(t, rt, authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", "")) {
			if it.Kind == attention.KindBackupVerifyFailed {
				out = append(out, it.Detail)
			}
		}
		return out
	}

	backup("old", 2*time.Hour, store.BackupVerificationStatusFailed)
	if got := details(); len(got) != 1 || !strings.Contains(got[0], "checksum mismatch") {
		t.Fatalf("items = %v, want the failed check", got)
	}
	backup("new", time.Hour, store.BackupVerificationStatusPassed)
	// Read directly: the feed above is cached.
	if it, ok := rt.backupVerifyFailedItem(ctx, "main"); ok {
		t.Errorf("item after a good backup = %+v, want none", it)
	}
}
