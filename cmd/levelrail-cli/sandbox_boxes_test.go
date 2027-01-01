package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSandboxExecOutputCannotDriveATerminal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"stdout":"\u001b]0;title\u0007one\n\u001b[2Jtwo\n","stderr":"\u001b[31mbad\n","exit_code":0}`))
	}))
	t.Cleanup(srv.Close)
	prev := stdoutIsTerminal
	t.Cleanup(func() { stdoutIsTerminal = prev })
	for _, tty := range []bool{true, false} {
		stdoutIsTerminal = func(io.Writer) bool { return tty }
		var stdout, stderr strings.Builder
		code := run("levelrail-cli-test", []string{"sandbox", "box", "exec", "sbx_1", "a", "ls", "--api-url", srv.URL}, &stdout, &stderr, envMap())
		if code != exitOK {
			t.Fatalf("exit = %d, stderr %s", code, stderr.String())
		}
		out := stdout.String()
		if tty && (strings.ContainsAny(out, "\x1b\x07") || !strings.Contains(out, "one\ntwo\nbad\n")) {
			t.Errorf("terminal output = %q", out)
		}
		if !tty && !strings.Contains(out, "\x1b[2Jtwo") {
			t.Errorf("piped output was altered: %q", out)
		}
	}
}

func TestSandboxSnapshotDeleteSendsConfirm(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.RequestURI()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var stdout, stderr strings.Builder
	code := run("levelrail-cli-test", []string{"sandbox", "snapshot", "delete", "acc", "sn_1", "--confirm", "sn_1", "--api-url", srv.URL},
		&stdout, &stderr, envMap())
	if code != exitOK || got != "DELETE /api/v1/sandbox/accounts/acc/snapshots/sn_1?confirm=sn_1" {
		t.Fatalf("exit %d, request %q, stderr %s", code, got, stderr.String())
	}
}

func TestSandboxProviderTextCannotDriveATerminal(t *testing.T) {
	const evil = `\u001b]0;title\u0007\u001b[2J`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + evil + `","name":"` + evil + `","state":"` + evil + `","status":"` + evil +
			`","url":"` + evil + `","access":"` + evil + `","token_url":"` + evil + `","console_unavailable":"` + evil + `"}`))
	}))
	t.Cleanup(srv.Close)
	for _, args := range [][]string{
		{"box", "expose", "acc", "a", "8080"},
		{"box", "create", "acc"},
		{"box", "fork", "acc", "a"},
		{"box", "pause", "acc", "a"},
		{"box", "resume", "acc", "a"},
		{"box", "logs", "acc", "a"},
		{"snapshot", "save", "acc", "a", "n"},
	} {
		var stdout, stderr strings.Builder
		code := run("levelrail-cli-test", append(append([]string{"sandbox"}, args...), "--api-url", srv.URL), &stdout, &stderr, envMap())
		if code != exitOK || strings.ContainsAny(stdout.String(), "\x1b\x07") {
			t.Errorf("%v: exit %d, output %q, stderr %s", args, code, stdout.String(), stderr.String())
		}
	}
}
