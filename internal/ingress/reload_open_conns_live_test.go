package ingress

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// tickBackend answers websocket upgrades with an echo, "/one" with a short body,
// and anything else with an endless flushed stream.
func tickBackend(t *testing.T) string {
	t.Helper()
	ws := upgradeEcho(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Upgrade") != "":
			ws.Config.Handler.ServeHTTP(w, r)
		case r.URL.Path == "/one":
			_, _ = io.WriteString(w, "ok")
		default:
			if r.URL.Path == "/sse" {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			for r.Context().Err() == nil {
				if _, err := fmt.Fprintf(w, "data: %d\n\n", time.Now().UnixNano()); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
			}
		}
	}))
	parkedReplicas.Store(s, struct{}{})
	return s.Listener.Addr().String()
}

type reloadRig struct {
	t    *testing.T
	d    *Driver
	addr string
	dir  string
	h    Hardening
}

func newReloadRig(t *testing.T, grace time.Duration, protocols []string) *reloadRig {
	t.Helper()
	h := DefaultHardening()
	h.Protocols, h.GracePeriod = protocols, grace
	r := &reloadRig{t: t, d: New(testLogger(t)), addr: fmt.Sprintf("127.0.0.1:%d", freePort(t)), dir: t.TempDir(), h: h}
	t.Cleanup(func() { _ = r.d.Stop(context.Background()) })
	return r
}

func (r *reloadRig) apply(routes ...ProxyRoute) {
	r.t.Helper()
	cfg, err := BuildRoutesConfig(RoutesOptions{ServerName: "open", ListenAddr: r.addr, StorageDir: r.dir, Hardening: &r.h, Routes: routes, TLS: true, RequestStats: true})
	if err != nil {
		r.t.Fatal(err)
	}
	cfg.Apps.HTTP.Servers["open"].AutomaticHTTPS = &AutoHTTPSConfig{DisableRedir: true}
	if err := r.d.Apply(context.Background(), cfg); err != nil {
		r.t.Fatalf("apply: %v", err)
	}
}

func tlsConf(protos ...string) *tls.Config {
	return &tls.Config{ServerName: "app.test", InsecureSkipVerify: true, NextProtos: protos} //nolint:gosec // test client against a throwaway internal CA
}

func h1Client() *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConf("http/1.1"), TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}}
}

func h2Client() *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConf(), ForceAttemptHTTP2: true}}
}

// openStream returns a check that reads fresh data from a held response.
func openStream(t *testing.T, c *http.Client, url string) func() error {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Host = "app.test"
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	br := bufio.NewReader(resp.Body)
	// Only a tick stamped after the check started counts, so buffered data cannot pass.
	check := func() error {
		start := time.Now()
		timeout := time.AfterFunc(5*time.Second, func() { _ = resp.Body.Close() })
		defer timeout.Stop()
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return err
			}
			if n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "data: ")), 10, 64); err == nil && n > start.UnixNano() {
				return nil
			}
		}
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	return check
}

func openSocket(t *testing.T, addr string) func() error {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, tlsConf("http/1.1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	_, _ = fmt.Fprint(conn, "GET / HTTP/1.1\r\nHost: app.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	br := bufio.NewReader(conn)
	if st, err := br.ReadString('\n'); err != nil || !strings.Contains(st, "101") {
		t.Fatalf("upgrade status %q err %v", st, err)
	}
	for {
		if l, err := br.ReadString('\n'); err != nil || l == "\r\n" {
			break
		}
	}
	return func() error {
		if _, err := fmt.Fprint(conn, "ping\n"); err != nil {
			return err
		}
		got, err := br.ReadString('\n')
		if err == nil && got != "ping\n" {
			err = fmt.Errorf("got %q", got)
		}
		return err
	}
}

// keptAlive warms a pooled connection and returns a check that sends a POST,
// which a client does not silently retry.
func keptAlive(t *testing.T, c *http.Client, url string) func() error {
	t.Helper()
	do := func() error {
		req, _ := http.NewRequest(http.MethodPost, url, nil)
		req.Host = "app.test"
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	if err := do(); err != nil {
		t.Fatal(err)
	}
	return do
}

func waitServing(t *testing.T, c *http.Client, url string) {
	t.Helper()
	var err error
	for range 100 {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Host = "app.test"
		var resp *http.Response
		if resp, err = c.Do(req); err == nil {
			_ = resp.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("ingress never served: %v", err)
}

// Open streams must outlive both a new domain and a deploy cutover. Idle
// connections are replaced, which a client absorbs by reconnecting.
func TestReload_OpenConnectionsSurvive(t *testing.T) {
	skipUnderLoad(t)
	setups := map[string]struct {
		grace     time.Duration
		protocols []string
	}{
		"default":                {0, []string{"h1", "h2", "h3"}},
		"grace, socket handover": {300 * time.Millisecond, []string{"h1", "h2"}},
	}
	for name, setup := range setups {
		for _, change := range []string{"add domain", "cutover"} {
			t.Run(name+"/"+change, func(t *testing.T) {
				r := newReloadRig(t, setup.grace, setup.protocols)
				old, next := tickBackend(t), tickBackend(t)
				app := ProxyRoute{Hosts: []string{"app.test"}, BackendDial: old}
				r.apply(app)
				base, h1, h2 := "https://"+r.addr, h1Client(), h2Client()
				waitServing(t, h1, base+"/one")
				held := map[string]func() error{
					"websocket":   openSocket(t, r.addr),
					"slow stream": openStream(t, h1Client(), base+"/slow"),
					"sse":         openStream(t, h1Client(), base+"/sse"),
					"h2 stream":   openStream(t, h2Client(), base+"/sse"),
				}
				idle := map[string]func() error{
					"h1 keep-alive": keptAlive(t, h1, base+"/one"),
					"h2 idle":       keptAlive(t, h2, base+"/one"),
				}
				if change == "cutover" {
					app.BackendDial = next
					r.apply(app)
				} else {
					r.apply(app, ProxyRoute{Hosts: []string{"new.test"}, BackendDial: next})
				}
				// Past the grace period, where a forced close would have happened.
				time.Sleep(setup.grace + 500*time.Millisecond)
				for _, checks := range []map[string]func() error{held, idle} {
					for what, check := range checks {
						if err := check(); err != nil {
							t.Errorf("%s broke: %v", what, err)
						}
					}
				}
			})
		}
	}
}
