package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// compareNode serves one live file through the helper container calls a comparison makes.
type compareNode struct{ bareRuntime }

func (compareNode) VolumeExists(context.Context, string) (bool, error) { return true, nil }
func (compareNode) Create(context.Context, docker.ContainerSpec) (string, error) {
	return "helper", nil
}
func (compareNode) Start(context.Context, string) error        { return nil }
func (compareNode) Remove(context.Context, string, bool) error { return nil }
func (compareNode) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	for i, a := range cmd {
		if a == "-c" {
			marker, _, _ := strings.Cut(cmd[i+1], " ")
			return io.NopCloser(strings.NewReader(marker + " 81a4 4 1000 /vol/cache/live.tmp\n")), nil
		}
	}
	return nil, errors.New("unexpected command")
}

func TestVolumeRestorePreviewAndExcludeCheck(t *testing.T) {
	db := openTestDB(t)
	dl := &fakeBackupDownloader{content: backupTar(t, map[string]string{"./conf.ini": "abc"})}
	rt := NewRouter(discardLogger(), testBrand(), db, WithBackupDownloader(dl),
		WithExecRuntime(func(string) (docker.Runtime, error) { return compareNode{}, nil }))
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedVolumeBackup(t, db, "bkh_1", store.BackupStatusSucceeded)
	if err := db.SetBackupExcludes(context.Background(), "bkh_1", []string{"cache"}); err != nil {
		t.Fatal(err)
	}
	const vol = "/api/v1/apps/web/volumes/data"
	const preview = vol + "/backups/bkh_1/restore-preview"

	var got volumeRestorePreviewResource
	rec := do(t, rt, cookie, http.MethodGet, preview, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	if got.Add.Files != 1 || got.Delete.Files != 1 || got.LeftOut.Bytes != 4 || !reflect.DeepEqual(got.ExcludedPaths, []string{"cache"}) || len(got.Changes) != 2 {
		t.Fatalf("preview = %+v", got)
	}
	if rec = do(t, rt, cookie, http.MethodGet, vol+"/backups/nope/restore-preview", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown backup = %d", rec.Code)
	}

	var check backup.ExcludeCheck
	rec = do(t, rt, cookie, http.MethodGet, vol+"/backup-policy/exclude-check?path=cache&path=none", "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &check) != nil || check.Excluded.Files != 1 || len(check.Rules) != 2 {
		t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(t, rt, cookie, http.MethodGet, vol+"/backup-policy/exclude-check?path=../x", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400", rec.Code)
	}

	// Both name files of the volume, so plain read is not enough.
	code, tok := mintToken(t, rt, cookie, `{"name":"reader","abilities":["`+AbilityRead+`"]}`)
	if code != http.StatusCreated {
		t.Fatalf("mint = %d", code)
	}
	for _, p := range []string{preview, vol + "/backup-policy/exclude-check?path=cache"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s with read = %d, want 403", p, rec.Code)
		}
	}

	dl.content = "SQLite format 3"
	if rec = do(t, rt, cookie, http.MethodGet, preview, ""); rec.Code != http.StatusConflict {
		t.Fatalf("database copy = %d, want 409", rec.Code)
	}
}

func TestVolumeBackupPolicy_Excludes(t *testing.T) {
	t.Parallel()
	rt, db := newProtectionRouter(t, &fakeBackupProtection{}, nil)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	const path = "/api/v1/apps/web/volumes/data/backup-policy"
	saved := func() []string {
		p, err := db.GetVolumeBackupPolicy(context.Background(), "web", "data")
		if err != nil {
			t.Fatal(err)
		}
		return p.Excludes
	}
	for _, step := range []struct {
		body string
		code int
		want []string
	}{
		{`{"excludes":["/cache/","logs/*.log"]}`, http.StatusOK, []string{"cache", "logs/*.log"}},
		{`{"excludes":["../etc"]}`, http.StatusBadRequest, []string{"cache", "logs/*.log"}},
		{`{"retain_daily":3}`, http.StatusOK, []string{"cache", "logs/*.log"}},
		{`{"excludes":[]}`, http.StatusOK, nil},
	} {
		if rec := do(t, rt, cookie, http.MethodPut, path, step.body); rec.Code != step.code {
			t.Fatalf("PUT %s = %d %s", step.body, rec.Code, rec.Body.String())
		}
		if got := saved(); !reflect.DeepEqual(got, step.want) {
			t.Fatalf("after %s saved = %q want %q", step.body, got, step.want)
		}
	}
	if rec := do(t, rt, cookie, http.MethodGet, path, ""); !strings.Contains(rec.Body.String(), `"excludes":[]`) {
		t.Fatalf("GET = %s", rec.Body.String())
	}
}
