//go:build !windows

package ingress

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shortDataDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "lr-admin-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestAdminSocketReplacesTCPAdmin(t *testing.T) {
	dataDir := shortDataDir(t)
	tcpAdmin := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	site := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	config := func(admin, server string) *Config {
		cfg, err := BuildProxyConfig(ProxyOptions{ServerName: server, ListenAddr: site, BackendDial: "127.0.0.1:1", StorageDir: dataDir, AdminListen: admin})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	ctx := context.Background()
	snapshots := newTestSnapshot(t)
	old := New(testLogger(t))
	old.SetSnapshot(snapshots, "bound")
	if err := old.Apply(ctx, config(tcpAdmin, "old")); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", tcpAdmin, time.Second)
	if err != nil {
		t.Fatalf("the old admin port must be open for this test to prove anything: %v", err)
	}
	_ = conn.Close()
	if err := old.Stop(ctx); err != nil {
		t.Fatal(err)
	}

	listen, err := PrepareAdminSocket(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	d := New(testLogger(t))
	d.SetSnapshot(snapshots, "bound")
	d.SetAdminListen(listen)
	if ok, err := d.RestoreSnapshot(ctx); !ok || err != nil {
		t.Fatalf("RestoreSnapshot = %v, %v", ok, err)
	}
	t.Cleanup(func() { _ = d.Stop(context.Background()) })

	sock := filepath.Join(dataDir, AdminSocketDirName, adminSocketName)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}}
	check := func(server string) {
		t.Helper()
		// The previous listener of this same process closes in the background after a load.
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			conn, err := net.DialTimeout("tcp", tcpAdmin, time.Second)
			if err != nil {
				break
			}
			_ = conn.Close()
			if time.Now().After(deadline) {
				t.Fatal("the admin endpoint still answers on TCP")
			}
		}
		for path, want := range map[string]os.FileMode{filepath.Dir(sock): 0o700, sock: 0o600} {
			fi, err := os.Lstat(path)
			if err != nil || fi.Mode().Perm() != want {
				t.Fatalf("%s: mode %v, %v, want %v", path, fi, err, want)
			}
		}
		resp, err := client.Get("http://localhost/config/apps/http/servers")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if body, _ := io.ReadAll(resp.Body); !strings.Contains(string(body), server) {
			t.Fatalf("admin config over the socket = %s, want server %q", body, server)
		}
	}
	check("old")
	// Reloads reuse the same socket.
	for _, name := range []string{"new-a", "new-b"} {
		if err := d.Apply(ctx, config(listen, name)); err != nil {
			t.Fatal(err)
		}
		check(name)
	}
}

func TestPrepareAdminSocketRefusesUnsafePlaces(t *testing.T) {
	linked := shortDataDir(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(linked, AdminSocketDirName)); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{
		"path too long": filepath.Join(shortDataDir(t), strings.Repeat("x", maxSocketPath)),
		"separator":     filepath.Join(shortDataDir(t), "a|b"),
		"symlink":       linked,
	} {
		if got, err := PrepareAdminSocket(dir); err == nil {
			t.Errorf("%s: got %q, want an error", name, got)
		}
	}
}
