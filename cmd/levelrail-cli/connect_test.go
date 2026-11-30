package main

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConnectRefusesInjectedTargets(t *testing.T) {
	good := []string{"root@203.0.113.5", "deploy@box.example.com", "box", "ubuntu@::1", "a_b.c-d@host-1"}
	for _, g := range good {
		if err := validateConnectTarget(g); err != nil {
			t.Errorf("%q refused: %v", g, err)
		}
	}
	bad := []string{"-oProxyCommand=x", "root@-oProxyCommand=x", "-root@host", "root@host;id", "root@host$(id)",
		"root@host name", "root@`id`", "a@b@c", "", "root@", "@host", "root@host|sh", "root@host\nx"}
	for _, b := range bad {
		if err := validateConnectTarget(b); err == nil {
			t.Errorf("%q accepted", b)
		}
	}
	if _, err := parseConnectArgs("t", []string{"--identity", "-oX", "root@h"}, io.Discard); err == nil {
		t.Error("identity with a leading dash accepted")
	}
	if _, err := parseConnectArgs("t", []string{"root@h", "other@h"}, io.Discard); err == nil {
		t.Error("two targets accepted")
	}
}

type fakeTunnel struct{ done chan struct{} }

func (f *fakeTunnel) Wait() error { <-f.done; return nil }
func (f *fakeTunnel) Stop()       {}

func TestConnectBuildsTunnelAndPairs(t *testing.T) {
	var gotSSH, gotPair []string
	opened := ""
	ft := &fakeTunnel{done: make(chan struct{})}
	restore := func(f func()) { t.Cleanup(f) }
	oldStart, oldPort, oldReady, oldOpen, oldPair := connectStartSSH, connectFreePort, connectReady, connectOpenBrowser, connectPair
	restore(func() {
		connectStartSSH, connectFreePort, connectReady, connectOpenBrowser, connectPair = oldStart, oldPort, oldReady, oldOpen, oldPair
	})
	connectStartSSH = func(_ context.Context, args []string, _ io.Writer) (tunnelProc, error) { gotSSH = args; return ft, nil }
	connectFreePort = func() (int, error) { return 45123, nil }
	connectReady = func(context.Context, string, <-chan struct{}, time.Duration) error { return nil }
	connectOpenBrowser = func(_ context.Context, u string) error { opened = u; return nil }
	connectPair = func(_ string, args []string, _, _ io.Writer, _ func(string) (string, bool)) int {
		gotPair = args
		close(ft.done)
		return exitOK
	}

	o, err := parseConnectArgs("t", []string{"--ssh-port", "2222", "deploy@box.example.com", "--profile", "lab"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := connectRun(context.Background(), "t", o, &out, io.Discard, func(string) (string, bool) { return "", false }); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	wantSSH := []string{"-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30",
		"-L", "127.0.0.1:45123:127.0.0.1:8080", "-p", "2222", "--", "deploy@box.example.com"}
	if !slices.Equal(gotSSH, wantSSH) {
		t.Errorf("ssh argv %q, want %q", gotSSH, wantSSH)
	}
	if want := []string{"--api-url", "http://127.0.0.1:45123", "--device", "--profile", "lab"}; !slices.Equal(gotPair, want) {
		t.Errorf("pair args %q, want %q", gotPair, want)
	}
	if opened != "http://127.0.0.1:45123/login" || !strings.Contains(out.String(), "setup link: http://127.0.0.1:45123/login") {
		t.Errorf("opened %q, output %q", opened, out.String())
	}
}

func TestControlPlaneBinaryCacheAndError(t *testing.T) {
	old := devCacheDir
	t.Cleanup(func() { devCacheDir = old })
	devCacheDir = func() (string, error) { return "/cache", nil }
	noEnv := func(string) (string, bool) { return "", false }
	none := func(string) (string, error) { return "", exec.ErrNotFound }
	cached := "/cache/levelrail/bin/levelrail"
	only := func(p string) func(string) bool { return func(s string) bool { return s == p } }

	if got, err := controlPlaneBinary("levelrail-cli", "", noEnv, "/usr/bin/levelrail-cli", only(cached), none); err != nil || got != cached {
		t.Fatalf("cache: got %q, %v", got, err)
	}
	// PATH wins over the cache so an installed binary is never shadowed by a stale cached one.
	onPath := func(string) (string, error) { return "/opt/bin/levelrail", nil }
	if got, _ := controlPlaneBinary("levelrail-cli", "", noEnv, "/usr/bin/levelrail-cli", only(cached), onPath); got != "/opt/bin/levelrail" {
		t.Fatalf("path order: got %q", got)
	}
	err := devBinaryNotFound("levelrail-cli", "levelrail", cached, "darwin", "arm64")
	if msg := err.Error(); !strings.Contains(msg, cached) || !strings.Contains(msg, "connect user@host") || !strings.Contains(msg, "--bin") {
		t.Errorf("darwin error not actionable: %s", msg)
	}
	if msg := devBinaryNotFound("levelrail-cli", "levelrail", "", "linux", "amd64").Error(); !strings.Contains(msg, "levelrail-linux-amd64") {
		t.Errorf("linux error not actionable: %s", msg)
	}
}
