package netguard

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestControlAllowing(t *testing.T) {
	const ownEnv = "APP_TEST_ALLOW_PRIVATE_NETWORKS"
	tests := []struct {
		name    string
		own     string
		notify  string
		addr    string
		wantErr bool
	}{
		{"private blocked by default", "", "", "10.0.0.5:80", true},
		{"own override allows private", "true", "", "10.0.0.5:80", false},
		{"shared notify override still allows", "", "true", "10.0.0.5:80", false},
		{"public always passes", "", "", "93.184.216.34:443", false},
		{"metadata ip blocked by default", "", "", "169.254.169.254:80", true},
		{"metadata ip blocked with the override", "true", "true", "169.254.169.254:80", true},
		{"zoned link-local blocked with the override", "true", "", "[fe80::1%eth0]:80", true},
		{"v6 metadata blocked with the override", "true", "", "[fd00:ec2::254]:80", true},
		{"tunneled metadata blocked with the override", "true", "", "[64:ff9b::a9fe:a9fe]:80", true},
		{"local nat64 blocked with the override", "true", "true", "[64:ff9b:1:a9fe:a9:fe00::]:80", true},
		{"mesh address allowed with the override", "true", "", "100.64.0.9:80", false},
		{"false value does not allow", "false", "false", "127.0.0.1:80", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(ownEnv, tt.own)
			t.Setenv(AllowPrivateEnv, tt.notify)
			err := controlAllowing(ownEnv, AllowPrivateEnv)(tt.addr)
			if tt.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrBlockedAddress) {
				t.Errorf("err = %v, want ErrBlockedAddress", err)
			}
		})
	}
}

func TestControlAllowingNoEnvNames(t *testing.T) {
	err := controlAllowing()("10.0.0.5:80")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}
}

// Turning the opt-in off must stop the very next request, on an idle connection and on one that is
// still busy with an earlier request. Until then connections are reused.
func TestNewClientAllowing_OptOutAppliesToTheNextRequest(t *testing.T) {
	const ownEnv = "APP_TEST_ALLOW_PRIVATE_NETWORKS"
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		for _, busy := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s busy=%v", proto, busy), func(t *testing.T) {
				t.Setenv(AllowPrivateEnv, "")
				t.Setenv(ownEnv, "true")
				var hits, conns atomic.Int32
				started, release := make(chan struct{}), make(chan struct{})
				srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					hits.Add(1)
					if r.URL.Path == "/slow" {
						close(started)
						<-release
					}
					w.WriteHeader(http.StatusNoContent)
				}))
				srv.EnableHTTP2 = proto == "HTTP/2.0"
				srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
					if s == http.StateNew {
						conns.Add(1)
					}
				}
				srv.StartTLS()
				defer srv.Close()

				client := NewClientAllowing(ownEnv, AllowPrivateEnv)
				roots := x509.NewCertPool()
				roots.AddCert(srv.Certificate())
				client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
				post := func(path string) error {
					resp, err := client.Post(srv.URL+path, "text/plain", strings.NewReader("credential"))
					if err != nil {
						return err
					}
					_ = resp.Body.Close()
					if resp.Proto != proto {
						return fmt.Errorf("proto = %s, want %s", resp.Proto, proto)
					}
					return nil
				}

				for range 3 {
					if err := post("/"); err != nil {
						t.Fatalf("POST with the opt-in on: %v", err)
					}
				}
				if n := conns.Load(); n != 1 {
					t.Errorf("3 requests used %d connections, want 1", n)
				}

				slowDone := make(chan struct{})
				if busy {
					go func() {
						defer close(slowDone)
						_ = post("/slow")
					}()
					<-started
				}
				t.Setenv(ownEnv, "false")
				before := hits.Load()
				if busy {
					close(release)
					<-slowDone
				}
				if err := post("/"); !errors.Is(err, ErrBlockedAddress) {
					t.Errorf("POST with the opt-in off: err = %v, want ErrBlockedAddress", err)
				}
				if n := hits.Load(); n != before {
					t.Errorf("server saw %d requests after the opt-in went off, want 0", n-before)
				}
			})
		}
	}
}
