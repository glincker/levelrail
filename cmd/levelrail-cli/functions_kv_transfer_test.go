package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type kvxFake struct {
	values    map[string]string
	puts      []string
	putStatus int
	// applyOnFail stores the value even though the write is answered with putStatus.
	applyOnFail bool
}

func (f *kvxFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	key := r.URL.Query().Get("key")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/functions/fn/kv":
		keys := []map[string]any{}
		total := 0
		for k, v := range f.values {
			keys = append(keys, map[string]any{"key": k, "size": len(v)})
			total += len(k) + len(v)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "keys": keys, "count": len(keys), "bytes": total,
			"limits": map[string]any{"max_key_bytes": 16, "max_value_bytes": 32, "max_keys": 5, "max_total_bytes": 200, "max_ttl_seconds": 3600}})
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/functions/fn/kv/value":
		v, ok := f.values[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"key": key, "value": v, "size": len(v)})
	case r.Method == http.MethodPut && r.URL.Path == "/api/v1/functions/fn/kv/value":
		var body struct{ Key, Value string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.puts = append(f.puts, body.Key)
		if f.putStatus == 0 || f.applyOnFail {
			f.values[body.Key] = body.Value
		}
		if f.putStatus != 0 {
			w.WriteHeader(f.putStatus)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func kvxRun(t *testing.T, f *kvxFake, args ...string) (string, int) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	args = append(args, "--token", "t", "--api-url", srv.URL)
	code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
	return stdout.String() + stderr.String(), code
}

func kvxFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRun_FunctionsKVImportPlanAndLimits(t *testing.T) {
	cases := []struct {
		name, file string
		extra      []string
		code       int
		puts       string
		want       string
	}{
		{"merge keeps existing", `{"a":"new","b":"same","c":"line\nbreak \"q\""}`, []string{"--yes"}, exitOK, "c", "1 new, 1 changed, 1 unchanged"},
		{"replace overwrites", `[{"key":"a","value":"new"}]`, []string{"--yes", "--replace"}, exitOK, "a", "1 changed"},
		{"dry run", `{"c":"x"}`, []string{"--dry-run"}, exitOK, "", "1 new"},
		{"value too large", `{"c":"` + strings.Repeat("x", 33) + `"}`, []string{"--yes"}, exitValidation, "", "1 too large"},
		{"too many keys", `{"c":"1","d":"1","e":"1","f":"1"}`, []string{"--yes"}, exitValidation, "", "the limit is 5"},
		{"doubled key", `{"c":"1","c":"2"}`, []string{"--yes"}, exitValidation, "", "twice"},
		{"not text", `{"c":1}`, []string{"--yes"}, exitValidation, "", "not text"},
		{"no confirmation", `{"c":"1"}`, nil, exitValidation, "", "--yes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &kvxFake{values: map[string]string{"a": "old", "b": "same"}}
			out, code := kvxRun(t, f, append([]string{"functions", "kv", "import", "fn", kvxFile(t, tc.file)}, tc.extra...)...)
			if code != tc.code || strings.Join(f.puts, ",") != tc.puts || !strings.Contains(out, tc.want) {
				t.Fatalf("code=%d puts=%v out=%s", code, f.puts, out)
			}
		})
	}
}

func TestRun_FunctionsKVImportFailedWrites(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		applied bool
		code    int
		want    string
	}{
		{"refused stops", http.StatusForbidden, false, exitAPIError, "1 not sent"},
		{"rate limit stops", http.StatusTooManyRequests, false, exitAPIError, "1 not sent"},
		{"unclear is not resent", http.StatusBadGateway, false, exitAPIError, "unconfirmed"},
		{"unclear but stored", http.StatusBadGateway, true, exitOK, "stored 2 of 2"},
		{"unavailable is not resent", http.StatusServiceUnavailable, false, exitAPIError, "unconfirmed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &kvxFake{values: map[string]string{}, putStatus: tc.status, applyOnFail: tc.applied}
			out, code := kvxRun(t, f, "functions", "kv", "import", "fn", kvxFile(t, `{"c":"1","d":"2"}`), "--yes")
			wantPuts := 1
			if tc.applied {
				wantPuts = 2
			}
			if code != tc.code || len(f.puts) != wantPuts || !strings.Contains(out, tc.want) {
				t.Fatalf("code=%d puts=%v out=%s", code, f.puts, out)
			}
		})
	}
}

func TestRun_FunctionsKVImportReadBackChecksExpiry(t *testing.T) {
	// The fake keeps no expiry, so a value that should expire is not what was sent.
	f := &kvxFake{values: map[string]string{}, putStatus: http.StatusBadGateway, applyOnFail: true}
	out, code := kvxRun(t, f, "functions", "kv", "import", "fn", kvxFile(t, `[{"key":"c","value":"1","ttl_seconds":60}]`), "--yes")
	if code != exitAPIError || !strings.Contains(out, "unconfirmed") {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestRun_FunctionsKVExport(t *testing.T) {
	f := &kvxFake{values: map[string]string{"a": "one\ntwo"}}
	path := filepath.Join(t.TempDir(), "out.json")
	out, code := kvxRun(t, f, "functions", "kv", "export", "fn", "--out", path)
	if code != exitOK || strings.Contains(out, "one") {
		t.Fatalf("code=%d out=%s", code, out)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
	data, err := os.ReadFile(path) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	entries, err := kvxParse(data)
	if err != nil || len(entries) != 1 || entries[0].Value != "one\ntwo" {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
	if out, code = kvxRun(t, f, "functions", "kv", "export", "fn", "--out", path); code != exitValidation || !strings.Contains(out, "--force") {
		t.Fatalf("overwrite: code=%d out=%s", code, out)
	}
	if out, code = kvxRun(t, f, "functions", "kv", "export", "fn", "--out", path, "--force"); code != exitOK {
		t.Fatalf("force: code=%d out=%s", code, out)
	}
}
