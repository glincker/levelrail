package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestVolumeRestoreRoutes_RefuseEmptyBackup(t *testing.T) {
	t.Parallel()
	inPlace := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, inPlace)
	asNewRT, asNewDB := newTestRouterWithVolumeCloneRestoreRunner(t, nil)
	// The runner is never reached, so a nil one only has to get past the "configured" check.
	asNewRT.volumeCloneRestoreRunner = struct{ VolumeCloneRestoreRunner }{}

	for path, target := range map[string]struct {
		rt *Router
		db *store.DB
	}{
		"/api/v1/apps/web/volumes/data/restore":        {rt, db},
		"/api/v1/apps/web/volumes/data/restore-as-new": {asNewRT, asNewDB},
	} {
		cookie := loginTestSession(t, target.rt, target.db)
		seedServiceWithVolume(t, target.db)
		seedVolumeBackup(t, target.db, "bkh_1", store.BackupStatusSucceeded)
		if err := target.db.SetBackupEmpty(context.Background(), "bkh_1"); err != nil {
			t.Fatal(err)
		}
		rec := do(t, target.rt, cookie, http.MethodPost, path, `{"backup_id":"bkh_1"}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "holds no files") {
			t.Errorf("%s = %d %s, want a 409 naming the empty backup", path, rec.Code, rec.Body.String())
		}
	}
	if len(inPlace.calls) != 0 {
		t.Fatal("a refused restore reached the runner")
	}
}

func seedEmptyVolumeBackup(t *testing.T, db *store.DB) {
	t.Helper()
	seedServiceWithVolume(t, db)
	seedVolumeBackup(t, db, "bkh_1", store.BackupStatusSucceeded)
	if err := db.SetBackupEmpty(context.Background(), "bkh_1"); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreToRoutes_RefuseEmptyBackup(t *testing.T) {
	t.Parallel()
	p := &fakeBackupProtection{known: true, restores: make(chan [3]string, 1)}
	rt, db := newProtectionRouter(t, p, nil)
	cookie := loginTestSession(t, rt, db)
	seedEmptyVolumeBackup(t, db)

	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore-to", `{"backup_id":"bkh_1"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "holds no files") {
		t.Errorf("restore-to = %d %s, want a 409 naming the empty backup", rec.Code, rec.Body.String())
	}

	rec = do(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/restore-to-node", `{"node_id":"n2"}`)
	var out appRestoreToNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 1 {
		t.Fatalf("restore-to-node = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if it := out.Items[0]; it.Status != restoreItemSkipped || !strings.Contains(it.Reason, "holds no files") {
		t.Errorf("item = %+v, want it skipped as empty", it)
	}

	select {
	case got := <-p.restores:
		t.Fatalf("a refused restore ran: %v", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRestoreVolumeFile_RefusesEmptyBackup(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	node := dirVolumeNode{dir: t.TempDir()}
	rt := NewRouter(discardLogger(), testBrand(), db, WithBackupDownloader(&fakeBackupDownloader{}),
		WithExecRuntime(func(string) (docker.Runtime, error) { return node, nil }))
	cookie := loginTestSession(t, rt, db)
	seedEmptyVolumeBackup(t, db)

	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/files/restore", `{"backup_id":"bkh_1","path":"a.txt"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "holds no files") {
		t.Errorf("file restore = %d %s, want a 409 naming the empty backup", rec.Code, rec.Body.String())
	}
}

func TestVerifyRestorePointBackups_RefusesEmptyBackup(t *testing.T) {
	t.Parallel()
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	seedEmptyVolumeBackup(t, db)

	err := rt.verifyRestorePointBackups(context.Background(), store.ProjectRestorePoint{Items: []store.ProjectRestorePointItem{
		{Kind: "volume", Name: "web", Volume: "data", BackupHistoryID: "bkh_1", Status: store.RestorePointReady},
	}})
	if err == nil || !strings.Contains(err.Error(), "holds no files") {
		t.Errorf("verify = %v, want an empty backup refusal", err)
	}
}
