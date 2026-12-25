package localmode

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRelayCarriesAResponseAfterTheRequestSideCloses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("both relay ends run in Linux containers")
	}
	// Socket paths are short on macOS, so t.TempDir with this test's name does not fit.
	dir, err := os.MkdirTemp("", "rl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lc := &net.ListenConfig{}
	backend, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = backend.Close() }()
	go func() {
		c, err := backend.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		got, _ := io.ReadAll(c)
		_, _ = c.Write(append([]byte("echo "), got...))
	}()

	// A socket file left by a killed instance must not stop the next start.
	if err := os.WriteFile(filepath.Join(dir, RoleHTTP+".sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ServeRelay(ctx, dir, map[string]string{RoleHTTP: backend.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	front, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go relayConns(ctx, front, "unix", relaySocket(dir, RoleHTTP))

	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", front.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(c); err != nil || string(got) != "echo hi" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestVerifyDevListenerOfAContainer(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	id := strings.Repeat("a", 64)
	reply := func(running bool, hostPort int) string {
		return fmt.Sprintf(`{"Id":%q,"State":{"Running":%t},"NetworkSettings":{"Ports":{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"%d"}]}}}`, id, running, hostPort)
	}
	check := func(t *testing.T, publisherID, body string) error {
		t.Helper()
		engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Api-Version", "1.45")
			if !strings.HasSuffix(r.URL.Path, "/_ping") && !strings.HasSuffix(r.URL.Path, "/containers/"+id+"/json") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, body)
		}))
		defer engine.Close()
		dir := t.TempDir()
		st := State{PID: os.Getpid(), DataDir: dir, Container: "x", Engine: "tcp://" + engine.Listener.Addr().String(), PublisherID: publisherID, Started: time.Now()}
		if err := WriteState(st); err != nil {
			t.Fatal(err)
		}
		return VerifyDevListener(context.Background(), dir, port)
	}
	for _, tc := range []struct {
		name, id, reply string
		ok              bool
	}{
		{"running and publishing", id, reply(true, port), true},
		{"stopped", id, reply(false, port), false},
		{"another port", id, reply(true, port+1), false},
		{"nothing published", id, `{"State":{"Running":true},"NetworkSettings":{"Ports":{"8080/tcp":null}}}`, false},
		{"empty answer", id, `{}`, false},
		{"unknown container", strings.Repeat("b", 64), reply(true, port), false},
		{"not an id", "--help", reply(true, port), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := check(t, tc.id, tc.reply); (err == nil) != tc.ok {
				t.Errorf("err = %v, want ok %v", err, tc.ok)
			}
		})
	}
	_ = ln.Close()
	if check(t, id, reply(true, port)) == nil {
		t.Error("a published port this user does not hold must be refused")
	}
}
