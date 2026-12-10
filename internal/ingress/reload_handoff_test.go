package ingress

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A connection accepted before a reload, whose request arrives while the config
// is being applied, must still be answered.
func TestReload_RequestOnJustAcceptedConnectionIsAnswered(t *testing.T) {
	for _, grace := range []time.Duration{0, 3 * time.Second} {
		t.Run("grace "+grace.String(), func(t *testing.T) {
			r := newReloadRig(t, grace, []string{"h1", "h2"})
			old, next := tickBackend(t), tickBackend(t)
			app := ProxyRoute{Hosts: []string{"app.test"}, BackendDial: old}
			r.apply(app)
			waitServing(t, h1Client(), "https://"+r.addr+"/one")

			conn, err := tls.Dial("tcp", r.addr, tlsConf("http/1.1"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

			app.BackendDial = next
			cfg, err := BuildRoutesConfig(RoutesOptions{ServerName: "open", ListenAddr: r.addr, StorageDir: r.dir, Hardening: &r.h, Routes: []ProxyRoute{app}, TLS: true, RequestStats: true})
			if err != nil {
				t.Fatal(err)
			}
			cfg.Apps.HTTP.Servers["open"].AutomaticHTTPS = &AutoHTTPSConfig{DisableRedir: true}
			applied := make(chan error, 1)
			go func() { applied <- r.d.Apply(context.Background(), cfg) }()
			time.Sleep(300 * time.Millisecond)

			_, _ = fmt.Fprint(conn, "GET /one HTTP/1.1\r\nHost: app.test\r\nConnection: close\r\n\r\n")
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatalf("request dropped by the reload: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d", resp.StatusCode)
			}
			if err := <-applied; err != nil {
				t.Fatalf("apply: %v", err)
			}
		})
	}
}
