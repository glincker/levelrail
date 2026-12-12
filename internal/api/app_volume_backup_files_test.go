package api

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func backupTar(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func untarGz(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	tr, err := volumeArchive(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[hdr.Name] = string(b)
	}
}

func TestVolumeBackupFiles_BrowseAndRestoreOne(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	if err := os.Mkdir(vol, 0o750); err != nil {
		t.Fatal(err)
	}
	content := backupTar(t, map[string]string{"./conf/app.ini": "old", "./top.txt": "t", "../../escape": "bad"})
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return dirVolumeNode{dir: vol}, nil }),
		WithBackupDownloader(&fakeBackupDownloader{content: content}))
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(context.Background(), "bkh_1", store.BackupStatusSucceeded, 9, "sum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	const vols = "/api/v1/apps/web/volumes/data"
	const list = vols + "/backups/bkh_1/files"
	const restore = vols + "/files/restore"

	var got volumeFileListResource
	rec := do(t, rt, cookie, http.MethodGet, list, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Entries) != 3 || got.Entries[0].Path != "conf" || got.Entries[0].Type != "dir" {
		t.Fatalf("list root = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, rt, cookie, http.MethodGet, list+"?path=conf", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"path":"conf/app.ini"`) {
		t.Fatalf("list conf = %d %s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"..", "../x", "conf/../.."} {
		if rec = do(t, rt, cookie, http.MethodGet, list+"?path="+p, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("list %q = %d, want 400", p, rec.Code)
		}
		body := `{"backup_id":"bkh_1","overwrite":true,"path":"` + p + `"}`
		if rec = do(t, rt, cookie, http.MethodPost, restore, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("restore %q = %d, want 400", p, rec.Code)
		}
	}
	if rec = do(t, rt, cookie, http.MethodGet, list+"?path=nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("list missing = %d", rec.Code)
	}

	body := `{"backup_id":"bkh_1","path":"conf/app.ini"}`
	if rec = do(t, rt, cookie, http.MethodPost, restore, body); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	live := filepath.Join(vol, "conf", "app.ini")
	if err := os.WriteFile(live, []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec = do(t, rt, cookie, http.MethodPost, restore, body); rec.Code != http.StatusConflict {
		t.Fatalf("restore over existing = %d, want 409", rec.Code)
	}
	if b, err := os.ReadFile(live); err != nil || string(b) != "live" { //nolint:gosec // test temp dir
		t.Fatalf("existing file changed: %q %v", b, err)
	}
	if err := os.Symlink(filepath.Join(base, "gone"), filepath.Join(vol, "top.txt")); err == nil {
		if rec = do(t, rt, cookie, http.MethodPost, restore, `{"backup_id":"bkh_1","path":"top.txt"}`); rec.Code != http.StatusConflict {
			t.Fatalf("restore over symlink = %d, want 409", rec.Code)
		}
	}
	rec = do(t, rt, cookie, http.MethodPost, restore, `{"backup_id":"bkh_1","path":"conf/app.ini","overwrite":true}`)
	if b, err := os.ReadFile(live); err != nil || rec.Code != http.StatusOK || string(b) != "old" { //nolint:gosec // test temp dir
		t.Fatalf("overwrite = %d %q %v", rec.Code, b, err)
	}

	rec = do(t, rt, cookie, http.MethodGet, list+"?path=conf&archive=tar.gz", "")
	if got := untarGz(t, rec); rec.Code != http.StatusOK || len(got) != 1 || got["conf/app.ini"] != "old" {
		t.Fatalf("folder download = %d %v", rec.Code, got)
	}
	rec = do(t, rt, cookie, http.MethodGet, list+"?archive=tar.gz", "")
	if got := untarGz(t, rec); len(got) != 3 || got["data/escape"] != "bad" || got["data/top.txt"] != "t" {
		t.Fatalf("root download = %d %v", rec.Code, got)
	}
	for q, want := range map[string]int{"path=..&archive=tar.gz": 400, "path=nope&archive=tar.gz": 404, "archive=zip": 400} {
		if rec = do(t, rt, cookie, http.MethodGet, list+"?"+q, ""); rec.Code != want {
			t.Fatalf("%s = %d, want %d", q, rec.Code, want)
		}
	}
	if err := writeBackupFolder(io.Discard, strings.NewReader(content), ".", "data", 2, nil, func() {}); !errors.Is(err, errFolderTooLarge) {
		t.Fatalf("over the size limit = %v", err)
	}

	limit := int32(rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyBackupBrowseMaxConcurrent)) //nolint:gosec // setting is capped at 32
	backupBrowsing.Add(limit)
	rec = do(t, rt, cookie, http.MethodGet, list, "")
	backupBrowsing.Add(-limit)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("list over the limit = %d, want 429", rec.Code)
	}

	writer := seedMatrixToken(t, db, "onefile-writer", []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive})
	reader := seedMatrixToken(t, db, "onefile-reader", []string{AbilityRead})
	for _, c := range []struct{ token, method, path, body string }{
		{writer, http.MethodPost, restore, `{"backup_id":"bkh_1","path":"conf/app.ini","overwrite":true}`},
		{reader, http.MethodGet, list, ""},
		{reader, http.MethodGet, list + "?archive=tar.gz", ""},
	} {
		req := httptest.NewRequestWithContext(context.Background(), c.method, c.path, strings.NewReader(c.body))
		bearer(c.token)(req)
		out := httptest.NewRecorder()
		rt.Handler().ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Fatalf("%s %s = %d %s, want 403", c.method, c.path, out.Code, out.Body.String())
		}
	}
}
