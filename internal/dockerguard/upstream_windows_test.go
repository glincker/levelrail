//go:build windows

package dockerguard

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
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

// The whole guard on Windows: listen on a unix socket in an ACL-protected folder, forward to a named pipe daemon.
func TestGuardRunsOnWindows(t *testing.T) {
	pipe := fmt.Sprintf(`%slevelrail-guard-e2e-%d`, pipePrefix, time.Now().UnixNano())
	ln, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	daemon := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("OK")) }),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = daemon.Serve(ln) }()
	t.Cleanup(func() { _ = daemon.Close() })

	upstream, err := UpstreamSocket("npipe:////./pipe/" + strings.TrimPrefix(pipe, pipePrefix))
	if err != nil {
		t.Fatal(err)
	}
	tun, _ := TunablesFromEnv(func(string) (string, bool) { return "", false })
	g := New(Config{
		Mode: ModeEnforce, Upstream: upstream, Grants: NewGrants(), Tunables: tun, Sink: &memorySink{},
		Policy: PolicyFromHardening(dockerHardeningForTest(), tun, "/srv/levelrail-test-data"),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dir := filepath.Join(shortTempDir(t), "g")
	srv, err := Listen(ctx, g, filepath.Join(dir, SocketName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	acl := sd.String()
	if !strings.Contains(acl, "D:P") || !strings.Contains(acl, user.User.Sid.String()) || !strings.Contains(acl, ";;;SY)") || !strings.Contains(acl, ";;;BA)") {
		t.Fatalf("socket dir ACL is not owner-only and protected: %s", acl)
	}
	for _, open := range []string{";;;WD)", ";;;BU)", ";;;AU)"} {
		if strings.Contains(acl, open) {
			t.Fatalf("socket dir ACL grants %s: %s", open, acl)
		}
	}

	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", srv.Socket)
	}}, Timeout: 10 * time.Second}
	resp, err := client.Get("http://docker/_ping")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ping through the guard: status %d", resp.StatusCode)
	}
}
