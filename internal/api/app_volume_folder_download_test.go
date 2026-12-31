package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func TestVolumeFolderDownload(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	if err := os.MkdirAll(filepath.Join(vol, "conf", "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{
		filepath.Join(vol, "conf", "app.ini"):    "a=1",
		filepath.Join(vol, "conf", "sub", "b"):   "bee",
		filepath.Join(base, "secret"):            "host",
		filepath.Join(vol, "outside-the-folder"): "no",
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(vol, "conf", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	node := dirVolumeNode{dir: vol}
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return node, nil }))
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	const content = "/api/v1/apps/web/volumes/data/files/content?archive=tar.gz&path="

	rec := do(t, rt, cookie, http.MethodGet, content+"conf", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download = %d %s", rec.Code, rec.Body.String())
	}
	gz, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for tr := tar.NewReader(gz); ; {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got[hdr.Name] = string(body)
	}
	if len(got) != 3 || got["conf/app.ini"] != "a=1" || got["conf/sub/b"] != "bee" {
		t.Fatalf("archive = %v", got)
	}

	for p, want := range map[string]int{
		"../secret": http.StatusBadRequest, "conf/link": http.StatusBadRequest,
		"conf/app.ini": http.StatusBadRequest, "nope": http.StatusNotFound,
	} {
		if rec := do(t, rt, cookie, http.MethodGet, content+p, ""); rec.Code != want {
			t.Errorf("%q = %d, want %d", p, rec.Code, want)
		}
	}

	for env, value := range map[string]string{"APP_VOLUME_FOLDER_MAX_ENTRIES": "2", "APP_VOLUME_FOLDER_MAX_MB": "1"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, value)
			if env == "APP_VOLUME_FOLDER_MAX_MB" {
				if err := os.WriteFile(filepath.Join(vol, "conf", "big"), make([]byte, 2<<20), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			rec := do(t, rt, cookie, http.MethodGet, content+"conf", "")
			if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "volume backup") {
				t.Fatalf("over cap = %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// heldVolumeNode serves file bytes from body and reports when a read starts and ends.
type heldVolumeNode struct {
	dirVolumeNode
	body            io.Reader
	started, closed chan struct{}
}

type heldFile struct {
	io.Reader
	closed chan struct{}
}

func (f heldFile) Close() error { f.closed <- struct{}{}; return nil }

func (n heldVolumeNode) VolumeRead(context.Context, string, string) (io.ReadCloser, error) {
	n.started <- struct{}{}
	return heldFile{n.body, n.closed}, nil
}

func newHeldVolumeRouter(t *testing.T, size int64, body io.Reader) (*Router, *http.Cookie, heldVolumeNode) {
	t.Helper()
	vol := t.TempDir()
	if err := os.WriteFile(filepath.Join(vol, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(vol, "f"), size); err != nil {
		t.Fatal(err)
	}
	node := heldVolumeNode{dirVolumeNode{dir: vol}, body, make(chan struct{}, 4), make(chan struct{}, 4)}
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return node, nil }))
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	return rt, cookie, node
}

func awaitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not happen", what)
	}
}

const heldFolderPath = "/api/v1/apps/web/volumes/data/files/content?archive=tar.gz&path=."

func TestVolumeFolderDownload_SlotLimit(t *testing.T) {
	t.Setenv("APP_VOLUME_FOLDER_DOWNLOADS", "1")
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	rt, cookie, node := newHeldVolumeRouter(t, 2, pr)
	first := httptest.NewRecorder()
	req := authedRequest(t, cookie, http.MethodGet, heldFolderPath, "")
	done := make(chan struct{})
	go func() { defer close(done); rt.Handler().ServeHTTP(first, req) }()
	awaitSignal(t, node.started, "first download")

	if rec := do(t, rt, cookie, http.MethodGet, heldFolderPath, ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("download over the limit = %d, want 429", rec.Code)
	}
	_, _ = pw.Write([]byte("ab"))
	awaitSignal(t, done, "end of the first download")
	go func() { _, _ = pw.Write([]byte("cd")) }()
	if rec := do(t, rt, cookie, http.MethodGet, heldFolderPath, ""); first.Code != http.StatusOK || rec.Code != http.StatusOK {
		t.Fatalf("first = %d, download after it ended = %d, want 200 for both", first.Code, rec.Code)
	}
}

func TestVolumeFolderDownload_StalledPeerIsCut(t *testing.T) {
	t.Setenv(streamWriteTimeoutEnv, "1")
	// Random bytes do not compress, so the socket buffers fill long before the sparse file ends.
	rt, cookie, node := newHeldVolumeRouter(t, 512<<20, rand.Reader)
	srv := httptest.NewServer(rt.Handler())
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	req := authedRequest(t, cookie, http.MethodGet, heldFolderPath, "")
	req.Host = srv.Listener.Addr().String()
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, node.started, "download")
	awaitSignal(t, node.closed, "release of the stalled download")
}
