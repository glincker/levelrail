package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRun_DatabasesRedis_SlowlogAndJSON(t *testing.T) {
	srv, got := newRecordingServer(t, `{"entries":[{"id":1,"time":2,"durationUs":30,"command":"SET\u001b[2J","argCount":2}],"truncated":false}`)
	stdout, _ := runCLIExpectOK(t, []string{"databases", "redis", "slowlog", "kv", "--api-url", srv.URL})
	if (*got)[0].path != "/api/v1/databases/kv/redis/slowlog" || strings.ContainsRune(stdout, 0x1b) || !strings.Contains(stdout, "MICROSECONDS") {
		t.Errorf("req=%+v out=%q", (*got)[0], stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"databases", "redis", "slowlog", "kv", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, `"durationUs"`) {
		t.Errorf("json out=%q", stdout)
	}
}

func TestRun_DatabasesRedisWrite_NeedsYes(t *testing.T) {
	srv, got := newRecordingServer(t, `{"action":"delete","key":"k"}`)
	var out, errb bytes.Buffer
	args := []string{"databases", "redis", "write", "kv", "delete", "k", "--api-url", srv.URL, "--token", "t"}
	if code := run("levelrail-cli", args, &out, &errb, envMap()); code == exitOK || len(*got) != 0 {
		t.Fatalf("without --yes: exit %d, req=%+v", code, *got)
	}
	stdout, _ := runCLIExpectOK(t, append(args, "--yes", "--json"))
	if len(*got) != 1 || (*got)[0].path != "/api/v1/databases/kv/redis/write" || !strings.Contains(stdout, `"delete"`) {
		t.Errorf("req=%+v out=%q", *got, stdout)
	}
}

func TestRun_DatabasesRedisWrite_SetNeedsAnExplicitValue(t *testing.T) {
	srv, got := newRecordingServer(t, `{"action":"set","key":"k"}`)
	dir := t.TempDir()
	file := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil { //nolint:gosec // G703: test temp dir
			t.Fatal(err)
		}
		return p
	}
	base := []string{"databases", "redis", "write", "kv", "set", "k", "--yes", "--json", "--api-url", srv.URL, "--token", "t"}
	for _, extra := range [][]string{
		{},
		{"--value", "", "--value-file", "x"},
		{"--value", "a", "--expected", "b", "--expected-file", "x"},
		{"--value-file", "-", "--expected-file", "-"},
	} {
		var out, errb bytes.Buffer
		if code := run("levelrail-cli", append(slices.Clone(base), extra...), &out, &errb, envMap()); code != exitValidation || len(*got) != 0 {
			t.Errorf("%q: exit %d, requests %+v", extra, code, *got)
		}
	}
	runCLIExpectOK(t, append(slices.Clone(base), "--value", "", "--expected-file", file("old", "before\n")))
	runCLIExpectOK(t, append(slices.Clone(base), "--value-file", file("new", "after")))
	if len(*got) != 2 {
		t.Fatalf("requests = %+v", *got)
	}
	if b := (*got)[0].body; !strings.Contains(b, `"expected":"before\n"`) || strings.Contains(b, `"value"`) {
		t.Errorf("empty value with expected file sent %s", b)
	}
	if b := (*got)[1].body; !strings.Contains(b, `"value":"after"`) {
		t.Errorf("value file sent %s", b)
	}
}
