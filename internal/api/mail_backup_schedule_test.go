package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/mailbackup"
	"github.com/glincker/levelrail/internal/store"
)

const mailSchedulePath = "/api/v1/mail/backup-schedule"

func mailScheduleRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	saveMailApp(t, db)
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	WithMailBackup(t.TempDir(), []age.Recipient{id.Recipient()}, []age.Identity{id}, nil)(rt)
	return rt, db, cookie
}

func TestMailBackupScheduleSaveAndValidate(t *testing.T) {
	rt, db, cookie := mailScheduleRouter(t)
	for _, body := range []string{`{"cron":"nope","keep":3}`, `{"cron":"0 3 * * *","keep":0}`, `{"cron":"0 0 30 2 *","keep":3}`} {
		if rec := mailBackupCall(t, rt, cookie, http.MethodPut, mailSchedulePath, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d %s", body, rec.Code, rec.Body)
		}
	}
	rec := mailBackupCall(t, rt, cookie, http.MethodPut, mailSchedulePath, `{"enabled":true,"cron":"0 3 * * *","keep":3}`)
	var got mailBackupScheduleResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || !got.Enabled || got.NextRunAt == "" || got.Keep != 3 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}

	tok := seedMatrixToken(t, db, "mail-ws", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	req := httptest.NewRequest(http.MethodPut, mailSchedulePath, strings.NewReader(`{"cron":"0 3 * * *","keep":1}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	denied := httptest.NewRecorder()
	rt.Handler().ServeHTTP(denied, req)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("a write-sensitive token must not schedule mail backups: %d %s", denied.Code, denied.Body)
	}
}

func TestMailBackupScheduleRunsMissedPointOnce(t *testing.T) {
	rt, db, _ := mailScheduleRouter(t)
	ctx := context.Background()
	saved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := db.SaveMailBackupSchedule(ctx, store.MailBackupSchedule{App: "mail", Enabled: true, Cron: "0 3 * * *", Keep: 3}, saved); err != nil {
		t.Fatal(err)
	}
	now := saved.Add(10 * 24 * time.Hour)

	busy, _ := rt.mail.backup.start("mail", "restore", "x")
	if err := rt.runDueMailBackups(ctx, now); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := db.GetMailBackupSchedule(ctx, "mail"); s.LastRunAt != "" {
		t.Fatalf("a busy app must keep the run due, got %+v", s)
	}
	rt.mail.backup.finish("mail", busy.ID, nil)

	// No container in the test, so the run fails, but it is claimed exactly once.
	if err := rt.runDueMailBackups(ctx, now); err != nil {
		t.Fatal(err)
	}
	first, _, _ := db.GetMailBackupSchedule(ctx, "mail")
	if first.LastStatus != store.MailBackupRunFailed || first.LastError == "" {
		t.Fatalf("want a recorded failure, got %+v", first)
	}
	if err := rt.runDueMailBackups(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := db.GetMailBackupSchedule(ctx, "mail"); again.LastRunAt != first.LastRunAt {
		t.Fatalf("missed points must run once: %s then %s", first.LastRunAt, again.LastRunAt)
	}
}

func TestMailBackupScheduleOffWhenAppRemoved(t *testing.T) {
	rt, db, _ := mailScheduleRouter(t)
	ctx := context.Background()
	if err := db.SaveMailBackupSchedule(ctx, store.MailBackupSchedule{App: "gone", Enabled: true, Cron: "0 3 * * *", Keep: 1}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := rt.runDueMailBackups(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := db.GetMailBackupSchedule(ctx, "gone"); s.Enabled {
		t.Fatalf("schedule of a removed app must be off: %+v", s)
	}
}

func TestPruneMailBackupsKeepsLastGood(t *testing.T) {
	sink := &mailbackup.LocalSink{Dir: t.TempDir()}
	put := func(id string, day int, verified, archive bool) {
		raw, _ := json.Marshal(mailbackup.Manifest{ID: id, CreatedAt: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC), Verified: verified})
		if err := os.WriteFile(filepath.Join(sink.Dir, mailbackup.ManifestName(id)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if archive {
			if err := os.WriteFile(filepath.Join(sink.Dir, "mail-"+id+".tar.zst.age"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("20260101T000000Z", 1, true, true)
	put("20260102T000000Z", 2, true, true)
	put("20260103T000000Z", 3, false, true)
	put("20260104T000000Z", 4, true, false)
	if err := pruneMailBackupsToKeep(context.Background(), sink, 1, ""); err != nil {
		t.Fatal(err)
	}
	ms, err := mailbackup.List(context.Background(), sink)
	if err != nil || len(ms) != 3 || ms[2].ID != "20260102T000000Z" {
		t.Fatalf("want the newest restorable backup and everything newer, got %+v %v", ms, err)
	}
}

func TestPruneMailBackupsNeverDeletesNewBackup(t *testing.T) {
	sink := &mailbackup.LocalSink{Dir: t.TempDir()}
	put := func(id string, day int, verified, archive bool) {
		raw, _ := json.Marshal(mailbackup.Manifest{ID: id, CreatedAt: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC), Verified: verified})
		if err := os.WriteFile(filepath.Join(sink.Dir, mailbackup.ManifestName(id)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if archive {
			if err := os.WriteFile(filepath.Join(sink.Dir, "mail-"+id+".tar.zst.age"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("20260101T000000Z", 1, true, true)
	put("20260102T000000Z", 2, true, true)
	if err := pruneMailBackupsToKeep(context.Background(), sink, 1, "20260101T000000Z"); err != nil {
		t.Fatal(err)
	}
	ms, err := mailbackup.List(context.Background(), sink)
	if err != nil || len(ms) != 2 {
		t.Fatalf("the backup just made must survive, got %+v %v", ms, err)
	}
}

// Leaving out ?app= must not reach a mail app the caller's policy hides.
func TestMailReadsWithoutAppCheckThePickedApp(t *testing.T) {
	rt, db, _ := mailScheduleRouter(t)
	open := storeUserWithAbilitiesForTest(t, db, "open@example.com", []string{AbilityRead})
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-mail", "Deny", "*", "app:mail", store.PrincipalTypeUser, denied.ID)
	for _, path := range []string{mailSchedulePath, "/api/v1/mail/backups", "/api/v1/mail/status"} {
		for _, c := range []struct {
			user string
			sees bool
		}{{open.ID, true}, {denied.ID, false}} {
			rec := mailBackupCall(t, rt, sessionCookieForTest(t, rt, c.user), http.MethodGet, path, "")
			if sees := rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), `"app":"mail"`); sees != c.sees {
				t.Errorf("GET %s = %d %s, want visible %v", path, rec.Code, rec.Body, c.sees)
			}
		}
	}
}
