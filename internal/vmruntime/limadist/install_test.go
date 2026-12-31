package limadist

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type entry struct {
	name, body, link string
	mode             int64
	kind             byte
}

func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: e.kind, Linkname: e.link}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func release(t *testing.T) []byte {
	return archive(t,
		entry{name: "./", kind: tar.TypeDir, mode: 0o755},
		entry{name: "./bin/limactl", body: "#!/bin/sh\n", mode: 0o755},
		entry{name: "./share/lima/lima-guestagent.Linux-aarch64.gz", body: "agent", mode: 0o644},
		entry{name: "./libexec/lima/lima-driver-krunkit", body: "driver", mode: 0o755},
		entry{name: "./share/man/man1/lima.1", body: "man", mode: 0o644},
		entry{name: "./share/doc/lima/templates", kind: tar.TypeSymlink, link: "../../lima/templates"},
	)
}

type server struct {
	body   []byte
	cut    int // send only this many bytes of the next answer
	ranges []string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.ranges = append(s.ranges, r.Header.Get("Range"))
	if want := "/v" + Version + "/fake.tar.gz"; r.URL.Path != want {
		http.NotFound(w, r)
		return
	}
	if s.cut > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(s.body)))
		_, _ = w.Write(s.body[:s.cut])
		s.cut = 0
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(s.body))
}

func setup(t *testing.T, body []byte) (*server, Options) {
	t.Helper()
	s := &server{body: body}
	h := httptest.NewServer(s)
	t.Cleanup(h.Close)
	sum := sha256.Sum256(body)
	a := Asset{Name: "fake.tar.gz", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
	return s, Options{DataDir: t.TempDir(), BaseURL: h.URL, asset: &a}
}

func leftovers(t *testing.T, dataDir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dataDir, distDir))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != lockName {
			out = append(out, e.Name())
		}
	}
	return out
}

func noPath(string) (string, error) { return "", errors.New("not on PATH") }

func TestInstallUnpacksOnlyWhatLimactlNeeds(t *testing.T) {
	_, o := setup(t, release(t))
	var last int64
	o.Progress = func(done, _ int64) { last = done }
	got, err := Install(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if last != o.asset.Size {
		t.Errorf("progress ended at %d of %d", last, o.asset.Size)
	}
	dist := filepath.Join(o.DataDir, distDir, Version)
	if got != PinnedPath(o.DataDir) {
		t.Errorf("path = %s", got)
	}
	if fi, err := os.Stat(got); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("limactl not runnable: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(dist, "share/lima/lima-guestagent.Linux-aarch64.gz")); err != nil {
		t.Error(err)
	}
	for _, skipped := range []string{"share/man", "share/doc"} {
		if _, err := os.Lstat(filepath.Join(dist, skipped)); !os.IsNotExist(err) {
			t.Errorf("%s was unpacked", skipped)
		}
	}
	if l := leftovers(t, o.DataDir); len(l) != 1 || l[0] != Version {
		t.Errorf("leftovers: %v", l)
	}
	if p, src, err := Find(o.DataDir, noPath); err != nil || p != got || src != SourceManaged {
		t.Errorf("Find = %s %s %v", p, src, err)
	}
}

func TestInstallResumesAfterAnInterruption(t *testing.T) {
	s, o := setup(t, release(t))
	s.cut = 40
	if _, err := Install(context.Background(), o); err == nil || !strings.Contains(err.Error(), "resume") {
		t.Fatalf("want an interruption, got %v", err)
	}
	if _, _, err := Find(o.DataDir, noPath); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a partial download must not be found: %v", err)
	}
	if _, err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if got := s.ranges[len(s.ranges)-1]; got != "bytes=40-" {
		t.Errorf("range = %q", got)
	}
}

func TestInstallRefetchesABadPartialOnce(t *testing.T) {
	s, o := setup(t, release(t))
	part := PartPath(o.DataDir, *o.asset)
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(s.ranges) != 2 || s.ranges[1] != "" {
		t.Errorf("ranges = %q", s.ranges)
	}
}

func TestInstallRefusesOtherContent(t *testing.T) {
	for name, change := range map[string]func(*server){
		"same size": func(s *server) { s.body = bytes.Repeat([]byte("x"), len(s.body)) },
		"larger":    func(s *server) { s.body = append(s.body, 'x') },
	} {
		s, o := setup(t, release(t))
		change(s)
		if _, err := Install(context.Background(), o); !errors.Is(err, ErrChecksum) {
			t.Errorf("%s: %v", name, err)
		}
		if l := leftovers(t, o.DataDir); len(l) != 0 {
			t.Errorf("%s leftovers: %v", name, l)
		}
	}
}

func TestInstallRefusesEscapingArchives(t *testing.T) {
	limactl := entry{name: "bin/limactl", body: "x", mode: 0o755}
	cases := map[string][]entry{
		"parent path":   {limactl, {name: "../evil", body: "x", mode: 0o644}},
		"absolute path": {limactl, {name: "/tmp/evil", body: "x", mode: 0o644}},
		"hidden parent": {limactl, {name: "share/lima/../../../evil", body: "x", mode: 0o644}},
		"symlink":       {limactl, {name: "share/lima/out", kind: tar.TypeSymlink, link: "/etc"}},
		"hard link":     {limactl, {name: "share/lima/out", kind: tar.TypeLink, link: "bin/limactl"}},
		"no limactl":    {{name: "share/lima/a", body: "x", mode: 0o644}},
	}
	for name, entries := range cases {
		_, o := setup(t, archive(t, entries...))
		if _, err := Install(context.Background(), o); err == nil {
			t.Errorf("%s: installed", name)
		}
		for _, l := range leftovers(t, o.DataDir) {
			if l != "fake.tar.gz.part" {
				t.Errorf("%s leftover: %s", name, l)
			}
		}
		if _, err := os.Stat(filepath.Join(o.DataDir, "evil")); !os.IsNotExist(err) {
			t.Errorf("%s: wrote outside the staging folder", name)
		}
	}
}

func TestInstallStalls(t *testing.T) {
	release := make(chan struct{})
	h := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(h.Close)
	t.Cleanup(func() { close(release) })
	_, o := setup(t, []byte("x"))
	o.BaseURL, o.Stall = h.URL, 50*time.Millisecond
	if _, err := Install(context.Background(), o); err == nil || !strings.Contains(err.Error(), "no data") {
		t.Fatalf("got %v", err)
	}
}

func TestFindOrderAndPinnedValues(t *testing.T) {
	dir := t.TempDir()
	onPath := func(string) (string, error) { return "/somewhere/limactl", nil }
	if p, src, err := Find(dir, onPath); err != nil || p != "/somewhere/limactl" || src != SourcePath {
		t.Fatalf("PATH: %s %s %v", p, src, err)
	}
	put := func(rel string) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	put(distDir + "/1.9.0/bin/limactl")
	older := put(distDir + "/1.10.0/bin/limactl")
	if p, _, _ := Find(dir, onPath); p != older {
		t.Errorf("newest older download: %s", p)
	}
	pinned := put(distDir + "/" + Version + "/bin/limactl")
	if p, _, _ := Find(dir, onPath); p != pinned {
		t.Errorf("pinned: %s", p)
	}
	manual := put("bin/limactl")
	if p, _, _ := Find(dir, onPath); p != manual {
		t.Errorf("manual: %s", p)
	}
	for arch, a := range assets {
		if b, err := hex.DecodeString(a.SHA256); err != nil || len(b) != sha256.Size || a.Size <= 0 {
			t.Errorf("%s: bad pin", arch)
		}
	}
}

func TestMirrorMustBeSecure(t *testing.T) {
	env := map[string]string{EnvBaseURL: "http://mirror.example.com/lima"}
	o, err := OptionsFromEnv("/d", "arm64", func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.URL(assets["arm64"]); err == nil {
		t.Error("plain http mirror accepted")
	}
	o.BaseURL = "https://mirror.example.com/lima/"
	if u, err := o.URL(assets["arm64"]); err != nil || u != "https://mirror.example.com/lima/v"+Version+"/"+assets["arm64"].Name {
		t.Errorf("%s %v", u, err)
	}
}

func TestTamperedMirrorIsRefusedAndTheNextSourceUsed(t *testing.T) {
	_, o := setup(t, release(t))
	bad := httptest.NewServer(&server{body: bytes.Repeat([]byte("x"), int(o.asset.Size))})
	t.Cleanup(bad.Close)
	o.Stall = time.Minute // Install sets this; fromSources is called directly here
	part := filepath.Join(t.TempDir(), "p.part")
	address := "/v" + Version + "/" + o.asset.Name
	f, err := fromSources(context.Background(), o, *o.asset, []string{bad.URL + address, o.BaseURL + address}, part)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func TestLocalArchiveMustMatchThePinnedChecksum(t *testing.T) {
	_, o := setup(t, release(t))
	o.File = filepath.Join(t.TempDir(), "lima.tgz")
	if err := os.WriteFile(o.File, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(context.Background(), o); !errors.Is(err, ErrChecksum) {
		t.Fatalf("err = %v, want ErrChecksum", err)
	}
}
