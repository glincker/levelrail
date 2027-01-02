package sshprovision

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	gliderssh "github.com/gliderlabs/ssh"
	"golang.org/x/crypto/ssh"
)

func TestRunReadsPastAnOverLongLine(t *testing.T) {
	t.Parallel()
	srv := &gliderssh.Server{Handler: func(s gliderssh.Session) {
		_, _ = io.WriteString(s, strings.Repeat("a", 2<<20)+"\nafter\n")
		_ = s.Exit(0)
	}}
	srv.AddHostKey(newHostSigner(t))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	go func() { _ = srv.Serve(ln) }()

	client, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{
		User: "root", HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // loopback test server
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := New("acme-agent", "Acme").run(ctx, client, "print", nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.HasSuffix(out, "\nafter\n") || len(out) > maxOutputLine+16 {
		t.Fatalf("output length %d, tail %q", len(out), out[max(0, len(out)-16):])
	}
}
