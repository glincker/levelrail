package api

import (
	"archive/tar"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type captureArchiveRuntime struct {
	*fakeArchiveRuntime
	dir  string
	hdr  *tar.Header
	body string
}

func (f *captureArchiveRuntime) CopyToContainer(_ context.Context, _, dir string, r io.Reader, _ int64) error {
	tr := tar.NewReader(r)
	h, err := tr.Next()
	if err != nil {
		return err
	}
	b, err := io.ReadAll(tr)
	f.dir, f.hdr, f.body = dir, h, string(b)
	return err
}

func newWriteFilesRouter(t *testing.T) (*captureArchiveRuntime, *Router, *store.DB) {
	t.Helper()
	fake := &captureArchiveRuntime{fakeArchiveRuntime: &fakeArchiveRuntime{
		fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}},
		tarBytes:           buildTar(t, []tar.Header{{Name: "app.conf", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 1000}}, "old"),
		stat:               docker.PathStat{Name: "app.conf", Size: 3, Mode: 0o600},
	}}
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return fake, nil }
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver))
	seedExecApp(t, db)
	return fake, rt, db
}

func TestContainerFiles_WriteKeepsModeAndAudits(t *testing.T) {
	fake, rt, db := newWriteFilesRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/container-files?path=/etc/app.conf", "new=1\n"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fake.dir != "/etc" || fake.hdr.Name != "app.conf" || fake.hdr.Mode != 0o600 || fake.hdr.Uid != 1000 || fake.body != "new=1\n" {
		t.Errorf("dir = %q, header = %+v, body = %q", fake.dir, fake.hdr, fake.body)
	}
	rows, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.Action == "app.container_file.write" && strings.Contains(e.Detail, `"size":6`) && !strings.Contains(e.Detail, "new=1") {
			return
		}
	}
	t.Errorf("no write audit row in %d rows", len(rows))
}

func TestContainerFiles_WriteAndDeleteRefusals(t *testing.T) {
	fake, rt, db := newWriteFilesRouter(t)
	cookie := loginTestSession(t, rt, db)
	reader := seedMatrixToken(t, db, "files-reader", []string{AbilityRead})

	for _, tc := range []struct{ method, query string }{
		{http.MethodPut, "?path=/a/../etc/passwd"},
		{http.MethodDelete, "?path=/&recursive=true"},
		{http.MethodDelete, "?path=/etc/&recursive=true"},
		{http.MethodDelete, "?path=/proc/1/root&recursive=true"},
		{http.MethodDelete, "?path=/usr/local/share&recursive=true"},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, tc.method, "/api/v1/apps/web/container-files"+tc.query, ""))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: status = %d, want 400, body = %s", tc.method, tc.query, rec.Code, rec.Body.String())
		}
	}
	rt.containerUploads.n.Store(defaultContainerFilesUploads)
	busy := httptest.NewRecorder()
	rt.Handler().ServeHTTP(busy, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/container-files?path=/etc/app.conf", "x"))
	if busy.Code != http.StatusTooManyRequests {
		t.Errorf("upload over the concurrency limit: status = %d, want 429", busy.Code)
	}
	rows, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, e := range rows {
		if e.Action == "app.container_file.delete" && e.StatusCode == http.StatusBadRequest && strings.Contains(e.Detail, `"recursive":true`) {
			refused++
		}
	}
	if refused != 4 {
		t.Errorf("audit rows for refused recursive deletes = %d, want 4", refused)
	}
	code := matrixDo(rt, http.MethodPut, "/api/v1/apps/web/container-files?path=/etc/app.conf", bearer(reader))
	if code != http.StatusForbidden {
		t.Errorf("read token write: status = %d, want 403", code)
	}
	if fake.hdr != nil || fake.calls != 0 {
		t.Errorf("container touched: calls = %d, header = %+v", fake.calls, fake.hdr)
	}
}
