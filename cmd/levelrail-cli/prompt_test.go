package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const promptTestProg = "levelrail-cli-test"

func promptEnv(t *testing.T, url, profile string) func(string) (string, bool) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	env := map[string]string{envLevelrailToken: "tok-secret", envLevelrailAPIURL: url, envPromptTTL: "30s"}
	if profile != "" {
		env[envLevelrailProfile] = profile
	}
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

func promptRun(t *testing.T, lookup func(string) (string, bool), args ...string) (string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(promptTestProg, append([]string{"prompt"}, args...), &out, &errb, lookup)
	return out.String(), code
}

func seedPromptCache(t *testing.T, profile, status string, at time.Time) {
	t.Helper()
	dir, err := configDir(promptTestProg)
	if err != nil {
		t.Fatal(err)
	}
	writePromptCache(promptCachePath(dir, profile), promptCache{Profile: profile, Status: status, CheckedAt: at})
}

func TestPrompt_HotPathMakesNoNetworkCall(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	lookup := promptEnv(t, srv.URL, "prod")
	seedPromptCache(t, "prod", promptOK, time.Now())
	out, code := promptRun(t, lookup, "--no-color")
	if code != exitOK || !strings.Contains(out, "lr:prod") || !strings.Contains(out, "ok") {
		t.Fatalf("code %d out %q", code, out)
	}
	seedPromptCache(t, "prod", promptOK, time.Now().Add(-time.Hour))
	if _, code = promptRun(t, lookup, "--no-color"); code != exitOK || hits.Load() != 0 {
		t.Fatalf("hot path contacted the server %d times", hits.Load())
	}
}

func TestPrompt_StaleCacheShowsUnknown(t *testing.T) {
	lookup := promptEnv(t, "http://127.0.0.1:1", "prod")
	seedPromptCache(t, "prod", promptOK, time.Now().Add(-time.Minute))
	out, _ := promptRun(t, lookup, "--no-color")
	if strings.TrimSpace(out) != "lr:prod ?" {
		t.Fatalf("got %q", out)
	}
	raw, _ := promptRun(t, lookup, "--json")
	var j promptJSON
	if err := json.Unmarshal([]byte(raw), &j); err != nil || !j.Stale || j.Status != promptUnknown || j.Profile != "prod" {
		t.Fatalf("json %q err %v", raw, err)
	}
}

func TestPrompt_RefreshWritesCacheAtomically(t *testing.T) {
	var auth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"current_version":"1.2.3"}`))
	}))
	lookup := promptEnv(t, srv.URL, "prod")
	out, code := promptRun(t, lookup, "--refresh")
	if code != exitOK || out != "" {
		t.Fatalf("refresh must print nothing, got %d %q", code, out)
	}
	if auth.Load() != "Bearer tok-secret" {
		t.Fatalf("auth header %v", auth.Load())
	}
	dir, _ := configDir(promptTestProg)
	cachePath := promptCachePath(dir, "prod")
	c, ok := readPromptCache(cachePath)
	if !ok || c.Status != promptOK || time.Since(c.CheckedAt) > time.Minute {
		t.Fatalf("cache %+v ok %v", c, ok)
	}
	if left, _ := filepath.Glob(cachePath + ".tmp-*"); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
	data, _ := os.ReadFile(cachePath) //nolint:gosec // test temp dir
	if strings.Contains(string(data), "tok-secret") || strings.Contains(string(data), srv.URL) {
		t.Fatalf("cache leaks a secret or URL: %s", data)
	}
	srv.Close()
	if out, _ = promptRun(t, lookup, "--refresh"); out != "" {
		t.Fatalf("got %q", out)
	}
	if c, _ = readPromptCache(cachePath); c.Status != promptDown {
		t.Fatalf("status %q", c.Status)
	}
}

func TestPrompt_ProfileNameSanitized(t *testing.T) {
	if got := cleanPromptName("pr\x1b[31mod\n é" + strings.Repeat("x", 80)); strings.ContainsAny(got, "\x1b\n é") || len(got) > promptNameMax {
		t.Fatalf("got %q", got)
	}
	lookup := promptEnv(t, "http://127.0.0.1:1", "a\x1b[2Jb")
	out, _ := promptRun(t, lookup, "--no-color")
	if strings.ContainsRune(out, 0x1b) {
		t.Fatalf("escape reached output: %q", out)
	}
}

func TestPrompt_NoProfileIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	out, code := promptRun(t, func(string) (string, bool) { return "", false })
	if code != exitOK || out != "" {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestPrompt_InitSnippets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("init contacted the network") }))
	defer srv.Close()
	lookup := promptEnv(t, srv.URL, "prod")
	for _, sh := range []string{"bash", "zsh", "fish"} {
		out, code := promptRun(t, lookup, "init", sh)
		if code != exitOK || !strings.Contains(out, promptTestProg+" prompt --refresh") || !strings.Contains(out, promptTestProg+" prompt 2>") {
			t.Fatalf("%s: code %d snippet %q", sh, code, out)
		}
	}
	if _, code := promptRun(t, lookup, "init", "tcsh"); code != exitUsage {
		t.Fatalf("unknown shell code %d", code)
	}
}
