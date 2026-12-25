package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type bucketDirFake struct {
	files    map[string]string
	maxBytes int
	quota    int
	puts     int
	times    map[string]time.Time
	lists    int
	onList   func(n int)
	onGet    func()
	next     string // when set, every page hands out this token
}

// server lists two keys per page so every test reads more than one.
func (f *bucketDirFake) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		key := r.URL.Query().Get("key")
		switch {
		case r.Method == http.MethodPut:
			f.puts++
			body, _ := io.ReadAll(r.Body)
			used := 0
			for _, v := range f.files {
				used += len(v)
			}
			switch {
			case f.maxBytes > 0 && len(body) > f.maxBytes:
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write([]byte(`{"error":"file is too large for a console upload"}`))
			case f.quota > 0 && used+len(body) > f.quota:
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write([]byte(`{"error":"bucket quota exceeded"}`))
			default:
				f.files[key] = string(body)
				_ = json.NewEncoder(w).Encode(apiclient.BucketObject{Key: key, Size: int64(len(body))})
			}
		case strings.HasSuffix(r.URL.Path, "/download"):
			if f.onGet != nil {
				f.onGet()
			}
			_, _ = w.Write([]byte(f.files[key]))
		case strings.HasSuffix(r.URL.Path, "/objects"):
			f.lists++
			if f.onList != nil {
				f.onList(f.lists)
			}
			var keys []string
			for k := range f.files {
				if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
					keys = append(keys, k)
				}
			}
			slices.Sort(keys)
			from, _ := strconv.Atoi(r.URL.Query().Get("token"))
			page := apiclient.BucketObjects{}
			for i := from; i < len(keys) && i < from+2; i++ {
				page.Objects = append(page.Objects, apiclient.BucketObject{Key: keys[i], Size: int64(len(f.files[keys[i]])), LastModified: f.times[keys[i]]})
			}
			if from+2 < len(keys) {
				page.Next = strconv.Itoa(from + 2)
			}
			if f.next != "" {
				page.Next = strings.ReplaceAll(f.next, "#", strconv.Itoa(f.lists))
			}
			_ = json.NewEncoder(w).Encode(page)
		case strings.HasSuffix(r.URL.Path, "/usage"):
			_ = json.NewEncoder(w).Encode(apiclient.BucketUsage{QuotaBytes: int64(f.quota)})
		case strings.HasSuffix(r.URL.Path, "/webhooks"):
			_, _ = w.Write([]byte(`[]`))
		default:
			_ = json.NewEncoder(w).Encode([]apiclient.StorageBucket{{ID: "b1", Public: true}})
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runBucketCopy(t *testing.T, url string, args ...string) (int, bucketDirResult, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append(args, "--json", "--api-url", url, "--token", "x")
	code := runStorageBuckets("levelrail-cli-test", args, &stdout, &stderr, envMap())
	var res bucketDirResult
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

func TestBucketsPutFolder(t *testing.T) {
	src, outside := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{".env": "k", "a.css": "new", "sub/deep/b.txt": "bb", ".git/config": "x"})
	writeTree(t, outside, map[string]string{"secret": "s"})
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(src, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	fake := &bucketDirFake{files: map[string]string{"site/a.css": "old!", "site/keep": "k", "site/z": "z"}}
	url := fake.server(t)

	code, _, out := runBucketCopy(t, url, "put", "-r", "b1", "site", src)
	if code != exitValidation || fake.puts != 0 || !strings.Contains(out, "--yes") {
		t.Fatalf("without --yes: code %d puts %d %s", code, fake.puts, out)
	}
	code, res, out := runBucketCopy(t, url, "put", "-r", "b1", "site", src, "--yes")
	if code != exitOK || len(res.New) != 2 || len(res.Changed) != 1 || len(res.Skipped) != 2 {
		t.Fatalf("code %d res %+v %s", code, res, out)
	}
	if !strings.Contains(out, "public") || !strings.Contains(out, ".env looks like") {
		t.Fatalf("missing warnings: %s", out)
	}
	want := map[string]string{"site/.env": "k", "site/a.css": "new", "site/sub/deep/b.txt": "bb", "site/keep": "k", "site/z": "z"}
	if !reflect.DeepEqual(fake.files, want) {
		t.Fatalf("remote = %v", fake.files)
	}
}

func TestBucketsPutFolderLimits(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a-big": "0123456789", "b": "ok", "c": "0123", "d": "x"})

	large := &bucketDirFake{files: map[string]string{}, maxBytes: 5}
	code, res, out := runBucketCopy(t, large.server(t), "put", "-r", "b1", "", src, "--yes")
	if code != exitAPIError || !reflect.DeepEqual(res.Copied, []string{"b", "c", "d"}) || len(res.Failed) != 1 {
		t.Fatalf("too large: code %d res %+v %s", code, res, out)
	}

	full := &bucketDirFake{files: map[string]string{}, quota: 13}
	code, res, out = runBucketCopy(t, full.server(t), "put", "-r", "b1", "", src, "--yes")
	if code != exitAPIError || full.puts != 3 || !reflect.DeepEqual(res.NotCopied, []string{"d"}) {
		t.Fatalf("quota: code %d puts %d res %+v %s", code, full.puts, res, out)
	}
}

func TestBucketsGetFolderStaysInside(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	dst := filepath.Join(base, "out")
	writeTree(t, dst, map[string]string{"old.txt": "before"})
	writeTree(t, outside, map[string]string{"victim": "v"})
	if err := os.Symlink(outside, filepath.Join(dst, "linked")); err != nil {
		t.Skip("symlinks unavailable")
	}
	bad := []string{"p/../escape", "p//etc/x", `p/a\b`, "p/bad\x1bname", "p/linked/victim", "p/Case", "p/case", "p/both"}
	fake := &bucketDirFake{files: map[string]string{"p/old.txt": "after", "p/sub/new.txt": "n", "p/both/in": "i", "p/dir/": "", "p/.git/hooks/x": "h"}}
	for _, key := range bad {
		fake.files[key] = "pwn"
	}
	url := fake.server(t)

	code, _, _ := runBucketCopy(t, url, "get", "-r", "b1", "p", "--out", dst)
	if code != exitValidation || readTree(t, dst)["old.txt"] != "before" {
		t.Fatalf("replaced without --yes, code %d", code)
	}
	code, res, out := runBucketCopy(t, url, "get", "-r", "b1", "p", "--out", dst, "--yes")
	if code != exitValidation || len(res.Failed) != len(bad) || strings.Contains(out, "\x1b") {
		t.Fatalf("code %d res %+v %q", code, res, out)
	}
	want := map[string]string{"old.txt": "after", "sub/new.txt": "n", "both/in": "i"}
	if got := readTree(t, dst); !reflect.DeepEqual(got, want) {
		t.Fatalf("local = %v", got)
	}
	if got := readTree(t, outside); !reflect.DeepEqual(got, map[string]string{"victim": "v"}) {
		t.Fatalf("outside = %v", got)
	}
	if got := readTree(t, base); len(got) != len(want) {
		t.Fatalf("escaped the target folder: %v", got)
	}
}

func TestBucketsFolderEndlessListing(t *testing.T) {
	prev := bucketMaxPages
	bucketMaxPages = 5
	t.Cleanup(func() { bucketMaxPages = prev })
	// A repeated token stops at once, fresh tokens stop at the page cap.
	for token, lists := range map[string]int{"same": 2, "new#": 5} {
		fake := &bucketDirFake{files: map[string]string{"a": "1"}, next: token}
		code, _, out := runBucketCopy(t, fake.server(t), "get", "-r", "b1", "", "--out", t.TempDir(), "--yes")
		if code != exitValidation || fake.lists != lists {
			t.Fatalf("%s: code %d lists %d %s", token, code, fake.lists, out)
		}
	}
}

func TestBucketsGetFolderShortDownload(t *testing.T) {
	dst := t.TempDir()
	fake := &bucketDirFake{files: map[string]string{"a": "0123456789", "b": "ok"}}
	fake.onGet = func() {
		if fake.files["a"] != "" {
			fake.files["a"] = "0123"
			fake.onGet = nil
		}
	}
	code, res, out := runBucketCopy(t, fake.server(t), "get", "-r", "b1", "", "--out", dst, "--yes")
	if code != exitValidation || len(res.Failed) != 1 || !reflect.DeepEqual(readTree(t, dst), map[string]string{"b": "ok"}) {
		t.Fatalf("code %d res %+v %s", code, res, out)
	}
}

func TestBucketsFolderChangedSincePlan(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a": "new!"})
	up := &bucketDirFake{files: map[string]string{"a": "old!"}, times: map[string]time.Time{}}
	up.onList = func(n int) {
		if n == 2 {
			up.times["a"] = time.Unix(100, 0) // same size, later write
		}
	}
	code, res, out := runBucketCopy(t, up.server(t), "put", "-r", "b1", "", src, "--yes")
	if code != exitValidation || up.puts != 0 || len(res.Failed) != 1 {
		t.Fatalf("upload: code %d puts %d res %+v %s", code, up.puts, res, out)
	}

	dst := t.TempDir()
	writeTree(t, dst, map[string]string{"a": "mine"})
	down := &bucketDirFake{files: map[string]string{"a": "them"}}
	down.onGet = func() {
		p := filepath.Join(dst, "a")
		if err := os.WriteFile(p, []byte("edit"), 0o600); err != nil {
			t.Error(err)
		}
		if err := os.Chtimes(p, time.Unix(100, 0), time.Unix(100, 0)); err != nil {
			t.Error(err)
		}
	}
	code, res, out = runBucketCopy(t, down.server(t), "get", "-r", "b1", "", "--out", dst, "--yes")
	if code != exitValidation || len(res.Failed) != 1 || readTree(t, dst)["a"] != "edit" {
		t.Fatalf("download: code %d res %+v %s", code, res, out)
	}
}

func TestBucketsFolderDryRunAndSkipSameSize(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"new": "n", "same": "aaaa"})
	fake := &bucketDirFake{files: map[string]string{"same": "bbbb"}}
	url := fake.server(t)

	code, res, out := runBucketCopy(t, url, "put", "-r", "b1", "", src, "--dry-run")
	if code != exitOK || !res.DryRun || fake.puts != 0 {
		t.Fatalf("dry run: code %d puts %d res %+v %s", code, fake.puts, res, out)
	}
	code, res, out = runBucketCopy(t, url, "put", "-r", "b1", "", src, "--skip-same-size", "--yes")
	if code != exitOK || !reflect.DeepEqual(res.Copied, []string{"new"}) || fake.files["same"] != "bbbb" {
		t.Fatalf("skip: code %d res %+v %s", code, res, out)
	}
}
