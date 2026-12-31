package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalDockerFindsColimaSocket(t *testing.T) {
	// A unix socket path is limited to about 104 bytes, too short for t.TempDir on macOS.
	home, err := os.MkdirTemp("/tmp", "d")
	if err != nil {
		t.Skip("no short temp dir:", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	sock := filepath.Join(home, ".colima", "default", "docker.sock")
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	for _, goos := range []string{"darwin", "linux"} {
		env := doctorDockerEnv(goos, vmEnvMap(map[string]string{"HOME": home}))
		// The host's own /var/run/docker.sock ranks first, so hide everything outside the temp home.
		exists := env.Exists
		env.Exists = func(p string) bool { return strings.HasPrefix(p, home) && exists(p) }
		c := unixEngineCheck(context.Background(), doctorCheckResource{}, env)
		if c.Status != "ok" || !strings.Contains(c.Message, sock) {
			t.Errorf("%s: %+v", goos, c)
		}
	}
}

func TestLocalDockerAndLocalPortDarwinFixes(t *testing.T) {
	env := doctorDockerEnv("darwin", vmEnvMap(nil))
	env.Exists = func(string) bool { return false }
	c := unixEngineCheck(context.Background(), doctorCheckResource{}, env)
	if c.Status != "fail" || c.Fix == "" {
		t.Fatalf("%+v", c)
	}
	port := portHolderFix("darwin", 443)
	if !strings.Contains(port, "lsof -nP -iTCP:443 -sTCP:LISTEN") {
		t.Errorf("port fix = %q", port)
	}
	for _, fix := range []string{c.Fix, port} {
		if strings.Contains(fix, "systemctl") || strings.Contains(fix, "ss -ltnp") {
			t.Errorf("linux command in darwin fix: %q", fix)
		}
	}
	if !strings.Contains(portHolderFix("linux", 80), "ss -ltnp 'sport = :80'") {
		t.Error("linux port fix changed")
	}
}
