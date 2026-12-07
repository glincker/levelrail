package ingress

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// upgradeEcho is a backend that completes a websocket-style upgrade and then
// echoes lines, so a test can hold a long-lived connection open.
func upgradeEcho(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			_, _ = io.WriteString(w, "plain")
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		sc := bufio.NewScanner(rw)
		for sc.Scan() {
			_, _ = rw.WriteString(sc.Text() + "\n")
			_ = rw.Flush()
		}
	}))
	parkedReplicas.Store(s, struct{}{})
	return s
}

// A config reload for one app (its backend moves, as on a restart) must not
// cut another app's open websocket or an in-flight request.
func TestReload_OtherAppsSocketsAndInflightSurvive(t *testing.T) {
	skipUnderLoad(t)
	addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	d := New(testLogger(t))
	t.Cleanup(func() { _ = d.Stop(context.Background()) })
	h := DefaultHardening()
	storage := t.TempDir()
	apply := func(a, b string) {
		t.Helper()
		cfg, err := BuildRoutesConfig(RoutesOptions{
			ServerName: "iso", ListenAddr: addr, StorageDir: storage, Hardening: &h,
			Routes: []ProxyRoute{
				{Hosts: []string{"a.test"}, BackendDial: a},
				{Hosts: []string{"b.test"}, BackendDial: b},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		cfg.Apps.HTTP.Servers["iso"].AutomaticHTTPS = &AutoHTTPSConfig{Disabled: true}
		if err := d.Apply(context.Background(), cfg); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}

	a1, a2 := newRelease(t, "a1"), newRelease(t, "a2")
	ws := upgradeEcho(t)
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			ws.Config.Handler.ServeHTTP(w, r)
			return
		}
		<-release
		_, _ = io.WriteString(w, "done")
	}))
	parkedReplicas.Store(slow, struct{}{})
	apply(a1.dial(), slow.Listener.Addr().String())
	waitListening(t, addr)

	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprint(conn, "GET / HTTP/1.1\r\nHost: b.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	br := bufio.NewReader(conn)
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if st, err := br.ReadString('\n'); err != nil || !strings.Contains(st, "101") {
		t.Fatalf("upgrade status %q err %v", st, err)
	}
	for {
		if l, err := br.ReadString('\n'); err != nil || l == "\r\n" {
			break
		}
	}
	echo := func(msg string) {
		t.Helper()
		_, _ = fmt.Fprintf(conn, "%s\n", msg)
		got, err := br.ReadString('\n')
		if err != nil || strings.TrimSpace(got) != msg {
			t.Fatalf("socket on the other app broke after a reload: got %q err %v", got, err)
		}
	}
	echo("before")

	inflight := make(chan string, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
		req.Host = "b.test"
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			inflight <- "err: " + err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		inflight <- string(b)
	}()
	time.Sleep(200 * time.Millisecond)

	// App A restarts three times: each is a full config reload.
	for _, dial := range []string{a2.dial(), a1.dial(), a2.dial()} {
		apply(dial, slow.Listener.Addr().String())
		echo("during " + dial)
	}

	close(release)
	select {
	case got := <-inflight:
		if got != "done" {
			t.Fatalf("in-flight request on the other app was cut by a reload: %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("in-flight request never finished")
	}
	echo("after")
}
