//go:build windows

package dockerguard

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

func TestUpstreamSocketWindowsPipe(t *testing.T) {
	for host, want := range map[string]string{
		"npipe:////./pipe/docker_engine":            `\\.\pipe\docker_engine`,
		"npipe:////./pipe/dockerDesktopLinuxEngine": `\\.\pipe\dockerDesktopLinuxEngine`,
		`npipe://\\.\pipe\docker_engine`:            `\\.\pipe\docker_engine`,
		"unix:///var/run/docker.sock":               "/var/run/docker.sock",
	} {
		got, err := UpstreamSocket(host)
		if err != nil || got != want {
			t.Errorf("UpstreamSocket(%q) = %q, %v; want %q", host, got, err, want)
		}
	}
	for _, bad := range []string{"npipe://", "npipe:////./pipe/", "npipe:////./pipe/a/b", "tcp://127.0.0.1:2375"} {
		if _, err := UpstreamSocket(bad); err == nil {
			t.Errorf("UpstreamSocket(%q) accepted", bad)
		}
	}
}

// The guard's upstream transport must speak HTTP over a real named pipe, the way Docker Desktop listens.
func TestDialUpstreamNamedPipe(t *testing.T) {
	pipe := fmt.Sprintf(`\\.\pipe\levelrail-guard-test-%d`, time.Now().UnixNano())
	ln, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("OK"))
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	upstream, err := UpstreamSocket("npipe:////./pipe/" + strings.TrimPrefix(pipe, pipePrefix))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialUpstream(ctx, upstream)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := fmt.Fprint(conn, "GET /_ping HTTP/1.1\r\nHost: docker\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
