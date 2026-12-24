package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rangeKey(at time.Time) string {
	return fmt.Sprintf("log-archive/service/api/%s/%019d.ndjson.gz", at.Format("2006/01/02/15"), at.UnixNano())
}

func rangeObject(t *testing.T, at time.Time, messages ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	for i, message := range messages {
		line := map[string]string{"resource": "service:api", "ts": at.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano), "message": message}
		if err := json.NewEncoder(zw).Encode(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeLogArchive lists one key per page, so every run follows the cursor.
func fakeLogArchive(t *testing.T, keys []string, objects map[string][]byte, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/download") {
			if status != 0 {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":"refused"}`))
				return
			}
			_, _ = w.Write(objects[r.URL.Query().Get("key")])
			return
		}
		i := 0
		if cursor := r.URL.Query().Get("cursor"); cursor != "" {
			_, _ = fmt.Sscan(cursor, &i)
		}
		page := map[string]any{"objects": []map[string]any{{"key": keys[i]}}}
		if i+1 < len(keys) {
			page["next"] = fmt.Sprint(i + 1)
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func gunzipFile(t *testing.T, name string) string {
	t.Helper()
	f, err := os.Open(name) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLogsFetchRange(t *testing.T) {
	early := time.Date(2026, 12, 22, 9, 58, 0, 0, time.UTC)
	late := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	keys := []string{rangeKey(late), rangeKey(early)}
	good := map[string][]byte{
		rangeKey(early): rangeObject(t, early, "before", "first"),
		rangeKey(late):  rangeObject(t, late, "second", "after"),
	}
	damaged := map[string][]byte{rangeKey(early): good[rangeKey(early)], rangeKey(late): good[rangeKey(late)][:20]}

	cases := []struct {
		name     string
		objects  map[string][]byte
		status   int
		extra    []string
		existing bool
		code     int
		lines    []string
		report   string
	}{
		{name: "cuts and joins across pages", objects: good, code: exitOK, lines: []string{"first", "second"}, report: "no archive from 2026-12-22T10:00:00Z to 2026-12-22T12:00:00Z"},
		{name: "grep", objects: good, extra: []string{"--grep", "seco"}, code: exitOK, lines: []string{"second"}, report: "wrote "},
		{name: "grep without a match", objects: good, extra: []string{"--grep", "nothing"}, code: exitOK, report: "match --grep"},
		{name: "damaged object", objects: damaged, code: exitCheckFailed, report: "could not read the hour 2026-12-22T12:00:00Z"},
		{name: "refused", objects: good, status: http.StatusForbidden, code: exitAPIError, report: "refused"},
		{name: "existing file", objects: good, existing: true, code: exitValidation, report: "--force"},
		{name: "force", objects: good, existing: true, extra: []string{"--force"}, code: exitOK, lines: []string{"first", "second"}},
		{name: "force without a match keeps the old file", objects: good, existing: true, extra: []string{"--force", "--grep", "nothing"}, code: exitOK, report: "was not changed, it holds an earlier result"},
		{name: "not changed in JSON", objects: good, existing: true, extra: []string{"--force", "--grep", "nothing", "--json"}, code: exitOK, report: `"not_changed"`},
		{name: "key with from", objects: good, extra: []string{"--key", "k"}, code: exitValidation, report: "--key cannot be combined"},
		{name: "from after to", objects: good, extra: []string{"--from", "2026-12-24"}, code: exitValidation, report: "is after --to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "api.ndjson.gz")
			if tc.existing {
				if err := os.WriteFile(out, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := append([]string{"logs", "fetch", "--target", "bkt_1", "--app", "api", "--from", "2026-12-22T09:59:00Z", "--to", "2026-12-22T12:01:00Z", "--out", out, "--api-url", fakeLogArchive(t, keys, tc.objects, tc.status)}, tc.extra...)
			var stdout, stderr bytes.Buffer
			if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != tc.code {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", code, tc.code, stdout.String(), stderr.String())
			}
			if all := stdout.String() + stderr.String(); !strings.Contains(all, tc.report) {
				t.Errorf("output %q does not contain %q", all, tc.report)
			}
			left, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			wantFiles := 0
			if tc.existing || len(tc.lines) > 0 {
				wantFiles = 1
			}
			if len(left) != wantFiles {
				t.Fatalf("files = %v, want %d", left, wantFiles)
			}
			if len(tc.lines) == 0 {
				return
			}
			got := gunzipFile(t, out)
			if strings.Count(got, "\n") != len(tc.lines) {
				t.Fatalf("lines = %q, want %v", got, tc.lines)
			}
			for _, want := range tc.lines {
				if !strings.Contains(got, `"message":"`+want+`"`) {
					t.Errorf("lines = %q, missing %q", got, want)
				}
			}
		})
	}
}

func TestLogsFetchRangeStdoutSkipsDuplicates(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	again := at.Add(time.Nanosecond)
	object := rangeObject(t, at, "once")
	url := fakeLogArchive(t, []string{rangeKey(at), rangeKey(again)}, map[string][]byte{rangeKey(at): object, rangeKey(again): object}, 0)

	stdout, stderr := runCLIExpectOK(t, []string{"logs", "fetch", "--target", "bkt_1", "--app", "api", "--from", "2026-12-22", "--to", "2026-12-23", "--out", "-", "--api-url", url})
	if strings.Count(stdout, "\n") != 1 || !strings.Contains(stdout, `"message":"once"`) {
		t.Errorf("stdout = %q, want the one log line only", stdout)
	}
	if !strings.Contains(stderr, "1 duplicate lines skipped") {
		t.Errorf("stderr = %q", stderr)
	}
}
