package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSSHHostsAndArgs(t *testing.T) {
	for host, ok := range map[string]bool{
		"box": true, "root@10.0.0.5": true, "me@[fe80::1]": true,
		"-oProxyCommand=x": false, "a b": false, "host;rm": false, "me@-x": false, "": false,
	} {
		if sshHostRe.MatchString(host) != ok {
			t.Errorf("%q: want %v", host, ok)
		}
	}
	args := sshArgs("box", 41000, 8080, false)
	if args[len(args)-2] != "--" || args[len(args)-1] != "box" || !slices.Contains(args, "StrictHostKeyChecking=ask") || !slices.Contains(args, "BatchMode=yes") {
		t.Fatalf("args = %v", args)
	}
	if !sshProfileUsable("") || !sshProfileUsable("http://127.0.0.1:41000") || sshProfileUsable("https://prod.example.com") {
		t.Fatal("profile rule")
	}
}

func TestOpenTunnel(t *testing.T) {
	old := sshCommand
	t.Cleanup(func() { sshCommand = old })
	sshCommand = func(ctx context.Context, _ ...string) *exec.Cmd { return exec.CommandContext(ctx, "false") }
	port, err := sshLocalPort("box")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := openTunnel(context.Background(), "box", port, 8080, false, time.Second, &out); err == nil || !strings.Contains(err.Error(), "ssh box") {
		t.Fatalf("refused: %v", err)
	}
	// A taken port gives another one.
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Skip("port not free on this machine")
	}
	defer func() { _ = l.Close() }()
	if next, err := sshLocalPort("box"); err != nil || next == port {
		t.Fatalf("port %d %v", next, err)
	}
}

func TestOpenTunnelRefusesAnotherListener(t *testing.T) {
	old := sshCommand
	t.Cleanup(func() { sshCommand = old })
	sshCommand = func(ctx context.Context, _ ...string) *exec.Cmd { return exec.CommandContext(ctx, "sleep", "5") }
	t.Cleanup(apiclient.SetSSHForwardCheck(func(context.Context, string, int) error { return errors.New("not our ssh") }))
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("no port")
	}
	var out bytes.Buffer
	if _, err := openTunnel(context.Background(), "box", addr.Port, 8080, false, time.Second, &out); err == nil || !strings.Contains(err.Error(), "not our ssh") {
		t.Fatalf("accepted: %v", err)
	}
}
