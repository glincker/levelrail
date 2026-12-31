package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseBackupDays(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt_1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bkh_1", DatabaseName: "main", TargetID: "tgt_1", ObjectKey: "k", StartedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}

	for query, days := range map[string]int{"": 30, "?days=1&timezone=Europe/Berlin": 1, "?days=366": 366} {
		rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/backup-days"+query, "")
		var got backupDaysResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("%q: status %d body %s", query, rec.Code, rec.Body.String())
		}
		if len(got.Days) != days || got.Days[days-1].Running != 1 {
			t.Errorf("%q: %d days, want %d with today's run last", query, len(got.Days), days)
		}
	}

	for path, want := range map[string]int{
		"main/backup-days?days=0":             http.StatusBadRequest,
		"main/backup-days?days=367":           http.StatusBadRequest,
		"main/backup-days?days=x":             http.StatusBadRequest,
		"main/backup-days?timezone=Mars/Base": http.StatusBadRequest,
		"ghost/backup-days":                   http.StatusNotFound,
	} {
		if rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/"+path, ""); rec.Code != want {
			t.Errorf("%s: status %d, want %d", path, rec.Code, want)
		}
	}

	const plaintext = "deploy-only" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_d", Name: "d", TokenHash: hashToken(plaintext), Abilities: []string{AbilityDeploy}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, "/api/v1/databases/main/backup-days", "", plaintext))
	if rec.Code != http.StatusForbidden {
		t.Errorf("token without read: status %d, want 403", rec.Code)
	}
}
