package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type cpDirFake struct {
	files     map[string]string
	extra     []apiclient.VolumeFileEntry // added to the root listing
	truncated bool
	putStatus int
	maxBytes  int
	puts      int
}

func (f *cpDirFake) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Query().Get("path")
		switch {
		case r.Method == http.MethodPut:
			f.puts++
			body, _ := io.ReadAll(r.Body)
			status := f.putStatus
			if status == 0 && f.maxBytes > 0 && len(body) > f.maxBytes {
				status = http.StatusRequestEntityTooLarge
			}
			if status != 0 {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":"refused\u001b[2J"}`))
				return
			}
			f.files[p] = string(body)
			_ = json.NewEncoder(w).Encode(apiclient.VolumeFileWrite{Path: p, Size: int64(len(body))})
		case strings.HasSuffix(r.URL.Path, "/content"):
			_, _ = w.Write([]byte(f.files[p]))
		default:
			_ = json.NewEncoder(w).Encode(f.list(p))
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (f *cpDirFake) list(dir string) apiclient.VolumeFileListing {
	seen := map[string]apiclient.VolumeFileEntry{}
	for p, content := range f.files {
		rest := p
		if dir != "" {
			var ok bool
			if rest, ok = strings.CutPrefix(p, dir+"/"); !ok {
				continue
			}
		}
		name, _, nested := strings.Cut(rest, "/")
		e := apiclient.VolumeFileEntry{Name: name, Path: path.Join(dir, name), Type: "file", Size: int64(len(content))}
		if nested {
			e.Type, e.Size = "dir", 0
		}
		seen[name] = e
	}
	out := apiclient.VolumeFileListing{Path: dir, Truncated: f.truncated}
	for _, e := range seen {
		out.Entries = append(out.Entries, e)
	}
	sort.Slice(out.Entries, func(i, j int) bool { return out.Entries[i].Name < out.Entries[j].Name })
	if dir == "" {
		out.Entries = append(out.Entries, f.extra...)
	}
	return out
}

func runCpDir(t *testing.T, url string, args ...string) (int, cpDirResult, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runAppsVolumesCp("levelrail-cli-test", append([]string{"-r", "--json", "--api-url", url, "--token", "x", "web", "data"}, args...), &stdout, &stderr, envMap())
	var res cpDirResult
	all := stderr.String() + stdout.String()
	if stdout.Len() > 0 {
		dec := json.NewDecoder(&stdout)
		if err := dec.Decode(&res); err != nil {
			t.Fatalf("stdout: %v", err)
		}
		if dec.More() {
			t.Fatal("stdout holds more than one document")
		}
	}
	return code, res, all
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, rerr := fs.ReadFile(os.DirFS(dir), p)
		out[p] = string(b)
		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestVolumesCpDirUpload(t *testing.T) {
	src, outside := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"a.css": "new", "sub/deep/b.txt": "bb", ".git/config": "x", "same.txt": "1234"})
	writeTree(t, outside, map[string]string{"secret": "s"})
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(src, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	fake := &cpDirFake{files: map[string]string{"themes/mine/same.txt": "abcd", "themes/mine/keep.txt": "k"}}
	url := fake.server(t)

	code, _, errOut := runCpDir(t, url, src, ":themes/mine")
	if code != exitValidation || fake.puts != 0 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("without --yes: code %d puts %d %s", code, fake.puts, errOut)
	}
	code, res, errOut := runCpDir(t, url, src, ":themes/mine", "--yes", "--skip-same-size")
	if code != exitOK || len(res.New) != 2 || len(res.SameSize) != 1 || len(res.Skipped) != 2 {
		t.Fatalf("code %d res %+v %s", code, res, errOut)
	}
	want := map[string]string{"themes/mine/a.css": "new", "themes/mine/sub/deep/b.txt": "bb", "themes/mine/same.txt": "abcd", "themes/mine/keep.txt": "k"}
	if !reflect.DeepEqual(fake.files, want) {
		t.Fatalf("remote = %v", fake.files)
	}
}

func TestVolumesCpDirUploadFailures(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a-big": "0123456789", "b": "ok"})

	fake := &cpDirFake{files: map[string]string{}, maxBytes: 5}
	code, res, errOut := runCpDir(t, fake.server(t), src, ":", "--yes")
	if code != exitAPIError || !reflect.DeepEqual(res.Copied, []string{"b"}) || len(res.Failed) != 1 || res.Failed[0].Path != "a-big" || strings.Contains(errOut, "\x1b") {
		t.Fatalf("too large: code %d res %+v %q", code, res, errOut)
	}

	protected := &cpDirFake{files: map[string]string{}, putStatus: http.StatusConflict}
	code, res, _ = runCpDir(t, protected.server(t), src, ":", "--yes")
	if code != exitAPIError || protected.puts != 1 || !reflect.DeepEqual(res.NotCopied, []string{"b"}) {
		t.Fatalf("protected: code %d puts %d res %+v", code, protected.puts, res)
	}

	cut := &cpDirFake{files: map[string]string{}, truncated: true}
	code, _, _ = runCpDir(t, cut.server(t), src, ":", "--yes")
	if code != exitValidation || cut.puts != 0 {
		t.Fatalf("truncated: code %d puts %d", code, cut.puts)
	}
}

func TestVolumesCpDirDownloadStaysInside(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	dst := filepath.Join(base, "out")
	writeTree(t, dst, map[string]string{"old.txt": "before"})
	writeTree(t, outside, map[string]string{"victim": "v"})
	if err := os.Symlink(outside, filepath.Join(dst, "linked")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if err := os.Symlink(filepath.Join(outside, "victim"), filepath.Join(dst, "filelink")); err != nil {
		t.Fatal(err)
	}
	hostile := []string{"..", "../escape", "/etc/x", `a\b`, "bad\x1bname"}
	fake := &cpDirFake{files: map[string]string{"old.txt": "after", "sub/new.txt": "n", "linked/victim": "pwn", "filelink": "pwn"}}
	for _, name := range hostile {
		fake.extra = append(fake.extra, apiclient.VolumeFileEntry{Name: name, Type: "file", Size: 1})
	}
	url := fake.server(t)

	code, _, _ := runCpDir(t, url, ":", dst)
	if code != exitValidation || readTree(t, dst)["old.txt"] != "before" {
		t.Fatalf("replaced without --yes, code %d", code)
	}
	code, res, errOut := runCpDir(t, url, ":", dst, "--yes")
	if code != exitValidation || len(res.Failed) != len(hostile)+2 || strings.Contains(errOut, "\x1b") {
		t.Fatalf("code %d res %+v %q", code, res, errOut)
	}
	if got := readTree(t, dst); !reflect.DeepEqual(got, map[string]string{"old.txt": "after", "sub/new.txt": "n"}) {
		t.Fatalf("local = %v", got)
	}
	if got := readTree(t, outside); !reflect.DeepEqual(got, map[string]string{"victim": "v"}) {
		t.Fatalf("outside = %v", got)
	}
	if got := readTree(t, base); len(got) != 2 {
		t.Fatalf("escaped the target folder: %v", got)
	}
}
