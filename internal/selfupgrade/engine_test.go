package selfupgrade_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/selfupgrade"
)

func engineTarball(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"package/bin/levelrail-core": "new-engine", "package/bin/levelrail-core.sig": "new-sig"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func engineDeliveryFor(t *testing.T, integrityOf, tgz []byte) *selfupgrade.EngineDelivery {
	t.Helper()
	sum := sha512.Sum512(integrityOf)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/pin":
			_, _ = w.Write([]byte("0.2.0\n"))
		case strings.HasSuffix(r.URL.Path, "/0.2.0"):
			_, _ = w.Write([]byte(`{"dist":{"integrity":"sha512-` + base64.StdEncoding.EncodeToString(sum[:]) + `","tarball":"` + srv.URL + `/tgz"}}`))
		case r.URL.Path == "/tgz":
			_, _ = w.Write(tgz)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &selfupgrade.EngineDelivery{
		Dir: t.TempDir(), Arch: "amd64", Registry: srv.URL,
		PinURL:  func(string) string { return srv.URL + "/pin" },
		Fetcher: selfupgrade.Fetcher{AllowHTTP: true, Client: srv.Client()},
	}
}

func readEngine(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, core.BundledName)) //nolint:gosec // test temp dir
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestEngineDeliveryInstallRevert(t *testing.T) {
	if selfupgrade.EngineFile != core.BundledName {
		t.Fatal("engine file name drifted from the server's")
	}
	tgz := engineTarball(t)
	for _, old := range []string{"", "old-engine"} {
		e := engineDeliveryFor(t, tgz, tgz)
		if old != "" {
			if err := os.WriteFile(filepath.Join(e.Dir, core.BundledName), []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.Stage(context.Background(), "v1.7.0"); err != nil {
			t.Fatal(err)
		}
		if got := readEngine(e.Dir); got != old {
			t.Fatalf("stage touched the live engine: %q", got)
		}
		if err := e.Install(); err != nil {
			t.Fatal(err)
		}
		if readEngine(e.Dir) != "new-engine" || !e.Current("v1.7.0") {
			t.Fatal("engine not installed")
		}
		if err := e.Revert(); err != nil {
			t.Fatal(err)
		}
		if got := readEngine(e.Dir); got != old || e.Current("v1.7.0") {
			t.Fatalf("after revert got %q, want %q", got, old)
		}
	}
}

func TestEngineDeliveryBadIntegrityKeepsOld(t *testing.T) {
	e := engineDeliveryFor(t, []byte("something else"), engineTarball(t))
	if err := os.WriteFile(filepath.Join(e.Dir, core.BundledName), []byte("old-engine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.Ensure(context.Background(), "v1.7.0"); err == nil {
		t.Fatal("expected an integrity error")
	}
	if readEngine(e.Dir) != "old-engine" {
		t.Fatal("old engine was replaced")
	}
	if note := selfupgrade.EngineNote(e.Dir); !strings.Contains(note, "previous copy") {
		t.Fatalf("note %q", note)
	}
}
