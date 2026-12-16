package api

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeArchiveRuntime struct {
	*fakeExecAppRuntime
	tarBytes []byte
	stat     docker.PathStat
	calls    int
	tarErr   error
}

func (f *fakeArchiveRuntime) CopyFromContainer(context.Context, string, string, int64) (io.ReadCloser, docker.PathStat, error) {
	f.calls++
	var r io.Reader = bytes.NewReader(f.tarBytes)
	if f.tarErr != nil {
		r = io.MultiReader(r, iotest.ErrReader(f.tarErr))
	}
	return io.NopCloser(r), f.stat, nil
}

func (f *fakeArchiveRuntime) CopyToContainer(context.Context, string, string, io.Reader, int64) error {
	return nil
}

func buildTar(t *testing.T, hdrs []tar.Header, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range hdrs {
		h := h
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(body))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write([]byte(body))
		}
	}
	_ = tw.Close()
	return buf.Bytes()
}

func TestContainerFiles_PathTraversalRejected(t *testing.T) {
	fake := &fakeArchiveRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}
	rt, db := newContainerFilesRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	for _, p := range []string{"etc", "/a/../../etc", "/a%00b", ""} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/container-files?path="+p, ""))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("path %q: status = %d, want 400, body = %s", p, rec.Code, rec.Body.String())
		}
	}
	if fake.calls != 0 {
		t.Errorf("CopyFromContainer called %d times, want 0 for rejected paths", fake.calls)
	}
}

func TestContainerFiles_ExecAccessOffForbidden(t *testing.T) {
	fake := &fakeArchiveRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}}
	rt, db := newContainerFilesRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)
	if err := db.SetServiceExecEnabled(context.Background(), "web", false); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"/api/v1/apps/web/container-files?path=/", "/api/v1/apps/web/container-files/download?path=/etc/hostname"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, u, ""))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", u, rec.Code)
		}
	}
	if fake.calls != 0 {
		t.Errorf("CopyFromContainer called %d times, want 0 when exec access is off", fake.calls)
	}
}

func TestContainerFiles_ListParsesDirectChildren(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	data := buildTar(t, []tar.Header{
		{Name: "etc/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: now},
		{Name: "etc/hostname", Typeflag: tar.TypeReg, Mode: 0o644, ModTime: now},
		{Name: "etc/conf.d/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: now},
		{Name: "etc/conf.d/deep.conf", Typeflag: tar.TypeReg, Mode: 0o644, ModTime: now},
	}, "web1\n")
	fake := &fakeArchiveRuntime{
		fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}},
		tarBytes:           data,
		stat:               docker.PathStat{Name: "etc", Mode: 0o755 | 1<<31},
	}
	rt, db := newContainerFilesRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/container-files?path=/etc", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	entries, truncated, err := parseDirArchive(bytes.NewReader(data), "etc", 10)
	if err != nil || truncated {
		t.Fatalf("parse: err=%v truncated=%v", err, truncated)
	}
	if len(entries) != 2 || entries[0].Name != "conf.d" || entries[0].Type != "dir" || entries[1].Name != "hostname" || entries[1].Size != 5 || entries[1].Mode != "644" {
		t.Errorf("entries = %+v, want conf.d dir then hostname file, no deep entries", entries)
	}
}

func TestContainerFiles_DownloadStreamsAndAudits(t *testing.T) {
	data := buildTar(t, []tar.Header{{Name: "hostname", Typeflag: tar.TypeReg, Mode: 0o644}}, "web1\n")
	fake := &fakeArchiveRuntime{
		fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}},
		tarBytes:           data,
		stat:               docker.PathStat{Name: "hostname", Size: 5, Mode: 0o644},
	}
	rt, db := newContainerFilesRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/container-files/download?path=/etc/hostname", ""))
	if rec.Code != http.StatusOK || rec.Body.String() != "web1\n" {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
	rows, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.Action == "app.container_file.downloaded" && strings.Contains(e.Detail, `"path":"/etc/hostname"`) && strings.Contains(e.Detail, `"size":5`) {
			return
		}
	}
	t.Errorf("no download audit row with path and size in %d rows", len(rows))
}

func newContainerFilesRouter(t *testing.T, fake *fakeArchiveRuntime) (*Router, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return fake, nil }
	return NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver)), db
}

func TestContainerFiles_BigFolderListsByExec(t *testing.T) {
	data := buildTar(t, []tar.Header{
		{Name: "big/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "big/deep", Typeflag: tar.TypeReg, Mode: 0o644},
	}, strings.Repeat("x", 4096))
	fake := &fakeArchiveRuntime{
		fakeExecAppRuntime: &fakeExecAppRuntime{
			inspectState: &docker.ContainerState{ID: "c1", Running: true},
			execReader:   io.NopCloser(strings.NewReader("f|5|644|1767323045.5|a|b\x00d|4096|755|1767323045|sub\x00")),
		},
		tarBytes: data[:1024],
		stat:     docker.PathStat{Name: "big", Mode: 0o755 | 1<<31},
	}
	fake.tarErr = docker.ErrArchiveTooLarge
	rt, db := newContainerFilesRouter(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/container-files?path=/big", ""))
	var got containerFilesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got.Truncated || len(got.Entries) != 2 || got.Entries[0].Name != "sub" || got.Entries[1].Name != "a|b" || got.Entries[1].Size != 5 {
		t.Errorf("listing = %+v, want sub then a|b, not truncated", got)
	}
	if strings.Join(fake.gotCmd[:2], " ") != "find /big" {
		t.Errorf("argv = %q, want find on the requested path", fake.gotCmd)
	}
}
