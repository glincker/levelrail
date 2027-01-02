package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestSandboxBoxRunFailureMessages(t *testing.T) {
	prev := sandboxPollInterval
	sandboxPollInterval = time.Millisecond
	t.Cleanup(func() { sandboxPollInterval = prev })
	tests := []struct {
		name            string
		create, deleted int
		hangup          bool
		want, not       []string
	}{
		{name: "server error on create", create: http.StatusBadGateway, want: []string{"may have been created", "sandbox box list acct"}},
		{name: "refused create", create: http.StatusBadRequest, not: []string{"may have been created"}},
		{name: "failed delete", deleted: http.StatusBadGateway, want: []string{"could not delete box b1", "sandbox box delete acct b1"}},
		{name: "hangup deletes the box", hangup: true, want: []string{"interrupted, will delete the box"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.hangup && runtime.GOOS == "windows" {
				t.Skip("no signals to send")
			}
			var deletes atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodDelete:
					deletes.Add(1)
					if tc.deleted != 0 {
						w.WriteHeader(tc.deleted)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/exec"):
					if tc.hangup {
						p, err := os.FindProcess(os.Getpid())
						if err == nil {
							err = p.Signal(syscall.SIGHUP)
						}
						if err != nil {
							t.Error(err)
							return
						}
						select {
						case <-r.Context().Done():
						case <-time.After(10 * time.Second):
							t.Error("the hangup did not cancel the command")
						}
						return
					}
					_, _ = w.Write([]byte(`{"exit_code":0}`))
				case r.Method == http.MethodPost:
					if tc.create != 0 {
						w.WriteHeader(tc.create)
						_, _ = w.Write([]byte(`{"error":"no"}`))
						return
					}
					_, _ = w.Write([]byte(`{"id":"b1","state":"running"}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			run("levelrail-cli-test", []string{"sandbox", "box", "run", "acct", "true", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, envMap())
			for _, w := range tc.want {
				if !strings.Contains(stderr.String(), w) {
					t.Errorf("stderr misses %q: %q", w, stderr.String())
				}
			}
			for _, w := range tc.not {
				if strings.Contains(stderr.String(), w) {
					t.Errorf("stderr has %q: %q", w, stderr.String())
				}
			}
			if tc.hangup && deletes.Load() != 1 {
				t.Errorf("deletes = %d, want 1", deletes.Load())
			}
		})
	}
}

func TestReadDrainCredentialHidesEchoAndPath(t *testing.T) {
	prevIn, prevTTY, prevPrompt := stdinSource, lockStdinIsTTY, promptHidden
	t.Cleanup(func() { stdinSource, lockStdinIsTTY, promptHidden = prevIn, prevTTY, prevPrompt })
	stdinSource = strings.NewReader("echoed\n")
	lockStdinIsTTY = func(io.Reader) bool { return true }
	promptHidden = func(io.Writer, string) (string, error) { return "typed-fake", nil }
	var errOut bytes.Buffer
	if got, err := readDrainCredential("-", &errOut); err != nil || got != "typed-fake" {
		t.Fatalf("terminal stdin was not prompted hidden: %v", err)
	}
	lockStdinIsTTY = func(io.Reader) bool { return false }
	if got, err := readDrainCredential("-", &errOut); err != nil || got != "echoed" {
		t.Fatalf("piped stdin was not read: %v", err)
	}
	mistaken := filepath.Join(t.TempDir(), "fake-credential-as-path")
	if _, err := readDrainCredential(mistaken, &errOut); err == nil || strings.Contains(err.Error(), "fake-credential-as-path") {
		t.Fatalf("read error = %v, want one without the path", err)
	}
}

func TestSandboxBoxCreateForkMayHaveCreated(t *testing.T) {
	for _, status := range []int{0, http.StatusBadGateway, http.StatusBadRequest} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if status == 0 {
				panic(http.ErrAbortHandler) // the reply is lost
			}
			w.WriteHeader(status)
		}))
		for _, args := range [][]string{{"create", "acct"}, {"fork", "acct", "b1"}} {
			var stdout, stderr bytes.Buffer
			args = append(append([]string{"sandbox", "box"}, args...), "--api-url", srv.URL, "--token", "t")
			run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			got := strings.Contains(stderr.String(), "may have been created")
			if want := status != http.StatusBadRequest; got != want {
				t.Errorf("%s status %d: hint = %t, want %t: %q", args[2], status, got, want, stderr.String())
			}
		}
		srv.Close()
	}
}
