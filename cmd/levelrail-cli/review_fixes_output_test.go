package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONOutputEscapesC1Controls(t *testing.T) {
	want := "a\u0080b\u009bc\u009fd \u00a0 é"
	writers := map[string]func(*bytes.Buffer) error{
		"value": func(b *bytes.Buffer) error { return writeJSONValue(b, map[string]string{"k": want}) },
		"line":  func(b *bytes.Buffer) error { return writeJSONLine(b, map[string]string{"k": want}) },
	}
	for name, write := range writers {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.ContainsAny(buf.String(), "\u0080\u009b\u009f") || !strings.Contains(buf.String(), `\u009b`) {
			t.Errorf("%s: C1 not escaped: %q", name, buf.String())
		}
		var got map[string]string
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil || got["k"] != want {
			t.Errorf("%s: decoded %q (%v), want %q", name, got["k"], err, want)
		}
	}
}

func TestRecentlyDeletedRestoreSaysAppIsStopped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"restored"}`))
	}))
	defer srv.Close()
	for kind, stopped := range map[string]bool{"app": true, "database": false} {
		out, _ := runCLIExpectOK(t, []string{"apps", "recently-deleted", "restore", kind, "web", "--api-url", srv.URL})
		if strings.Contains(out, "stopped") != stopped {
			t.Errorf("restore %s: output %q, want stopped=%v", kind, out, stopped)
		}
	}
}

func TestRestoreCommandsPrintJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"restored"}`))
	}))
	defer srv.Close()
	for _, cmd := range [][]string{
		{"apps", "restore", "web"},
		{"apps", "recently-deleted", "restore", "app", "web"},
		{"apps", "recently-deleted", "restore", "database", "web"},
	} {
		out, _ := runCLIExpectOK(t, append(cmd, "--json", "--api-url", srv.URL))
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || got["status"] != "restored" {
			t.Errorf("%v: output %q (%v), want the API result as JSON", cmd, out, err)
		}
	}
}

func TestUpgradeNowHelpListsWait(t *testing.T) {
	var out, errOut bytes.Buffer
	run("levelrail-cli-test", []string{"databases", "upgrade-now", "--help"}, &out, &errOut, envMap())
	line := ""
	for _, l := range strings.Split(out.String()+errOut.String(), "\n") {
		if strings.Contains(l, "databases upgrade-now <name>") {
			line = l
		}
	}
	if !strings.Contains(line, "[--wait]") {
		t.Errorf("upgrade-now usage line lacks --wait: %q", line)
	}
}
