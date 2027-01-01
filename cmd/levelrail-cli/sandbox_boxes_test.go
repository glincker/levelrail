package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestSandboxExecExitsWithTheCommandsCode(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  int
	}{
		{`{"exit_code":3}`, 3},
		{`{"exit_code":0,"timed_out":true}`, 124},
		{`{"exit_code":-1}`, 1},
		{`{"exit_code":256}`, 1},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(tc.reply))
		}))
		var stdout, stderr strings.Builder
		code := run("levelrail-cli-test", []string{"sandbox", "box", "exec", "acc", "a", "false", "--json", "--api-url", srv.URL}, &stdout, &stderr, envMap())
		srv.Close()
		if code != tc.want || !strings.Contains(stdout.String(), `"exit_code"`) {
			t.Errorf("%s: exit %d, want %d, output %q", tc.reply, code, tc.want, stdout.String())
		}
	}
}

func TestSandboxBoxRunDeletesTheBoxUnlessKept(t *testing.T) {
	prev := sandboxPollInterval
	sandboxPollInterval = time.Millisecond
	t.Cleanup(func() { sandboxPollInterval = prev })
	for _, tc := range []struct {
		name       string
		execStatus int
		flags      []string
		want       int
		deletes    int
	}{
		{"success", http.StatusOK, nil, 3, 1},
		{"exec fails", http.StatusBadGateway, nil, exitAPIError, 1},
		{"keep", http.StatusOK, []string{"--keep"}, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deletes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodDelete:
					deletes++
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/exec"):
					w.WriteHeader(tc.execStatus)
					_, _ = w.Write([]byte(`{"exit_code":3}`))
				case r.Method == http.MethodPost:
					_, _ = w.Write([]byte(`{"id":"b1","state":"creating"}`))
				default:
					_, _ = w.Write([]byte(`{"boxes":[{"id":"b1","state":"running"}]}`))
				}
			}))
			defer srv.Close()
			var stdout, stderr strings.Builder
			args := append([]string{"sandbox", "box", "run", "acc", "false", "--api-url", srv.URL}, tc.flags...)
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if code != tc.want || deletes != tc.deletes {
				t.Fatalf("exit %d want %d, deletes %d want %d, stderr %s", code, tc.want, deletes, tc.deletes, stderr.String())
			}
		})
	}
}

func TestSandboxBoxesListShowsTimeLeft(t *testing.T) {
	deleteAt := time.Now().Add(150 * time.Minute).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"boxes":[{"id":"b1","state":"running","delete_at":"` + deleteAt + `"},{"id":"b2","state":"running"}],"limit":3}`))
	}))
	t.Cleanup(srv.Close)
	var stdout, stderr strings.Builder
	code := run("levelrail-cli-test", []string{"sandbox", "box", "list", "acc", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	out := stdout.String()
	if code != exitOK || !strings.Contains(out, "TIME LEFT") || !strings.Contains(out, "2h29m left") {
		t.Fatalf("exit %d, output %q, stderr %s", code, out, stderr.String())
	}
}
