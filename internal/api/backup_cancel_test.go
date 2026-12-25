package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type fakeRunCanceler struct {
	calls []string
	err   error
}

func (f *fakeRunCanceler) Cancel(kind store.RunKind, id, by string) error {
	f.calls = append(f.calls, string(kind)+":"+id+":"+by)
	return f.err
}

func seedCancelableRuns(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	seedVolumeBackup(t, db, "bkh_1", store.BackupStatusRunning)
	if err := db.StartBackupDrill(ctx, store.BackupDrill{ID: "bkd1", BackupHistoryID: "bkh_1", ResourceKind: "volume", ServiceName: "web", VolumeName: "data", StartedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartRestoreHistory(ctx, store.RestoreHistory{ID: "rsh_1", ResourceKind: "volume", ServiceName: "web", VolumeName: "data", BackupHistoryID: "bkh_1", StartedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
}

const (
	cancelBackupPath  = "/api/v1/backups/runs/bkh_1/cancel"
	cancelDrillPath   = "/api/v1/backups/drills/bkd1/cancel"
	cancelRestorePath = "/api/v1/backups/restores/rsh_1/cancel"
)

func saveCancelToken(t *testing.T, db *store.DB, ability string) string {
	t.Helper()
	id := "tok-" + ability
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: id, Name: id, TokenHash: hashToken(id), Abilities: []string{ability}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCancelRunsByAbility(t *testing.T) {
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	seedCancelableRuns(t, db)
	read, write, root := saveCancelToken(t, db, AbilityRead), saveCancelToken(t, db, AbilityWriteSensitive), saveCancelToken(t, db, AbilityRoot)
	if rec := tokenDo(rt, root, "", cancelBackupPath); rec.Code != http.StatusNotImplemented {
		t.Fatalf("without a canceler = %d, want 501", rec.Code)
	}
	for _, tc := range []struct {
		token, path string
		want        int
		call        string
	}{
		{read, cancelBackupPath, http.StatusForbidden, ""},
		{read, cancelDrillPath, http.StatusForbidden, ""},
		{write, cancelRestorePath, http.StatusForbidden, ""},
		{write, cancelBackupPath, http.StatusAccepted, "backup:bkh_1:token:" + write},
		{write, cancelDrillPath, http.StatusAccepted, "drill:bkd1:token:" + write},
		{root, cancelRestorePath, http.StatusAccepted, "restore:rsh_1:token:" + root},
		{root, "/api/v1/backups/runs/nope/cancel", http.StatusNotFound, ""},
		{root, "/api/v1/backups/drills/nope/cancel", http.StatusNotFound, ""},
		{root, "/api/v1/backups/restores/nope/cancel", http.StatusNotFound, ""},
	} {
		c := &fakeRunCanceler{}
		rt.runCancels = c
		rec := tokenDo(rt, tc.token, "", tc.path)
		if rec.Code != tc.want || strings.Join(c.calls, ",") != tc.call {
			t.Errorf("%s %s = %d %s calls %v, want %d %q", tc.token, tc.path, rec.Code, rec.Body, c.calls, tc.want, tc.call)
		}
	}
}

func TestCancelRunConflicts(t *testing.T) {
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	seedCancelableRuns(t, db)
	root := saveCancelToken(t, db, AbilityRoot)
	for path, err := range map[string]error{cancelBackupPath: backup.ErrRunNotRunning, cancelRestorePath: backup.ErrRestorePastSwap} {
		rt.runCancels = &fakeRunCanceler{err: err}
		if rec := tokenDo(rt, root, "", path); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), err.Error()) {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestCancelRunHidesDeniedApp(t *testing.T) {
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	seedCancelableRuns(t, db)
	denyTokenFor(t, db, AbilityWriteSensitive, "app:web")
	c := &fakeRunCanceler{}
	rt.runCancels = c
	for _, path := range []string{cancelBackupPath, cancelDrillPath} {
		if rec := tokenDo(rt, "tok-ws", "", path); rec.Code != http.StatusNotFound {
			t.Errorf("%s denied = %d %s, want 404", path, rec.Code, rec.Body)
		}
	}
	if len(c.calls) != 0 {
		t.Errorf("a denied caller reached the run: %v", c.calls)
	}
}

// A backup left by an earlier app of the same name is not this app's to touch.
func TestCancelRunHidesForeignBackup(t *testing.T) {
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	seedCancelableRuns(t, db)
	write := saveCancelToken(t, db, AbilityWriteSensitive)
	if _, err := db.ExecContext(context.Background(), `UPDATE backup_history SET instance_id = 'earlier' WHERE id = 'bkh_1'`); err != nil {
		t.Fatal(err)
	}
	c := &fakeRunCanceler{}
	rt.runCancels = c
	for _, path := range []string{cancelBackupPath, cancelDrillPath} {
		if rec := tokenDo(rt, write, "", path); rec.Code != http.StatusNotFound || len(c.calls) != 0 {
			t.Errorf("%s foreign = %d calls %v, want 404", path, rec.Code, c.calls)
		}
	}
}
