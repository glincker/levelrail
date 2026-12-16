package ingress

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every Server field is either copied to the plain HTTP twin or kept off it.
// A new field fails here until someone decides whether it is safe without TLS.
var (
	plainSafeServerFields = map[string]bool{
		"Listen": true, "Routes": true, "AutomaticHTTPS": true,
		"ReadHeaderTimeout": true, "ReadTimeout": true, "WriteTimeout": true, "IdleTimeout": true,
		"MaxHeaderBytes": true, "Protocols": true,
		"TrustedProxies": true, "TrustedProxiesStrict": true, "ClientIPHeaders": true, "Errors": true,
	}
	plainUnsafeServerFields = map[string]bool{
		"ListenerWrappers":      true, // set by Apply for every server
		"TLSConnectionPolicies": true, // turns an fd listener into TLS
	}
)

func TestPlainServer_EveryFieldIsClassified(t *testing.T) {
	typ := reflect.TypeOf(Server{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if plainSafeServerFields[name] == plainUnsafeServerFields[name] {
			t.Errorf("Server.%s must be listed in exactly one of plainSafeServerFields or plainUnsafeServerFields", name)
		}
	}
}

func TestPlainServer_CopiesOnlySafeFields(t *testing.T) {
	main := &Server{}
	v := reflect.ValueOf(main).Elem()
	for i := 0; i < v.NumField(); i++ {
		fillNonZero(t, v.Field(i), v.Type().Field(i).Name)
	}
	main.Protocols = []string{"h1", "h2", "h3"}
	plain := plainServer(main, "fd/9")
	pv := reflect.ValueOf(plain).Elem()
	for i := 0; i < pv.NumField(); i++ {
		name := pv.Type().Field(i).Name
		if plainUnsafeServerFields[name] && !pv.Field(i).IsZero() {
			t.Errorf("plain server carries %s from the TLS server", name)
		}
	}
	if !reflect.DeepEqual(plain.Routes, main.Routes) || plain.IdleTimeout != main.IdleTimeout || plain.Errors != main.Errors {
		t.Error("plain server dropped a plain-safe field")
	}
	if strings.Join(plain.Protocols, ",") != "h1,h2" {
		t.Errorf("plain protocols = %v, want h3 dropped", plain.Protocols)
	}
	if plain.AutomaticHTTPS == nil || !plain.AutomaticHTTPS.Disabled {
		t.Error("plain server must disable automatic HTTPS")
	}
}

func fillNonZero(t *testing.T, f reflect.Value, name string) {
	t.Helper()
	switch f.Kind() {
	case reflect.String:
		f.SetString("x")
	case reflect.Int:
		f.SetInt(1)
	case reflect.Bool:
		f.SetBool(true)
	case reflect.Slice:
		f.Set(reflect.MakeSlice(f.Type(), 1, 1))
	case reflect.Pointer:
		f.Set(reflect.New(f.Type().Elem()))
	default:
		t.Fatalf("Server.%s has kind %s: teach fillNonZero about it", name, f.Kind())
	}
}

// ingressSettingSets are the setting combinations an upgraded instance can
// carry: hardening off, the 1.6.2 defaults, and every TLS floor and profile.
func ingressSettingSets() map[string]*Hardening {
	sets := map[string]*Hardening{"hardening off": nil}
	for _, minV := range []string{"", "1.2", "1.3"} {
		for _, profile := range []string{TLSProfileCompatible, "modern"} {
			h := DefaultHardening()
			h.TLSMinVersion, h.TLSCipherProfile = minV, profile
			h.TrustedProxies = []string{"173.245.48.0/20"}
			sets[fmt.Sprintf("hardening min=%q profile=%s", minV, profile)] = &h
		}
	}
	return sets
}

// TestPlainListeners_NeverCarryTLS covers every server that listens on the
// HTTP port (plain twin and redirect, inherited and self-bound), after Apply's handoff rewrite too.
func TestPlainListeners_NeverCarryTLS(t *testing.T) {
	for name, h := range ingressSettingSets() {
		for _, inherited := range []bool{true, false} {
			for _, plainHTTP := range []bool{true, false} {
				opts := RoutesOptions{
					ServerName: "edge", ListenAddr: ":8443", HTTPPort: 8088,
					TLS: true, PlainHTTP: plainHTTP, HTTPRedirect: !plainHTTP,
					Routes:    []ProxyRoute{{Hosts: []string{"app.example.com"}, BackendDial: "127.0.0.1:9"}},
					Hardening: h,
				}
				if inherited {
					opts.Inherited = &InheritedSockets{HTTPS: 3, HTTP: 4, HTTPSPort: 8443, HTTPPort: 8088}
				}
				cfg, err := BuildRoutesConfig(opts)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, c := range []*Config{cfg, withHandoff(cfg)} {
					for srvName, srv := range c.Apps.HTTP.Servers {
						if !listensOnHTTPPort(srv, inherited) {
							continue
						}
						if len(srv.TLSConnectionPolicies) > 0 {
							t.Errorf("%s inherited=%v plain=%v: %s on the HTTP port has a TLS policy", name, inherited, plainHTTP, srvName)
						}
						for _, p := range srv.Protocols {
							if p == "h3" {
								t.Errorf("%s: %s on the HTTP port lists h3", name, srvName)
							}
						}
					}
				}
			}
		}
	}
}

func listensOnHTTPPort(s *Server, inherited bool) bool {
	for _, l := range s.Listen {
		if (inherited && l == "fd/4") || (!inherited && listenPort(l) == 8088) {
			return true
		}
	}
	return false
}

// TestPlainHTTP_InheritedSocketLive runs the real Caddy config on an fd
// listener, as systemd socket activation hands it over, for every setting set.
func TestPlainHTTP_InheritedSocketLive(t *testing.T) {
	skipUnderLoad(t)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "app ok")
	}))
	defer app.Close()

	for name, h := range ingressSettingSets() {
		t.Run(name, func(t *testing.T) {
			httpsFD, _ := inheritedListener(t)
			httpFD, httpPort := inheritedListener(t)
			cfg, err := BuildRoutesConfig(RoutesOptions{
				ServerName: "sock", TLS: true, PlainHTTP: true, HTTPPort: httpPort,
				Routes:     []ProxyRoute{{Hosts: []string{"app.test"}, BackendDial: app.Listener.Addr().String()}},
				Inherited:  &InheritedSockets{HTTPS: httpsFD, HTTP: httpFD, HTTPSPort: 0, HTTPPort: httpPort},
				Hardening:  h,
				StorageDir: t.TempDir(),
			})
			if err != nil {
				t.Fatal(err)
			}
			d := New(testLogger(t))
			if err := d.Apply(context.Background(), cfg); err != nil {
				t.Fatalf("apply: %v", err)
			}
			t.Cleanup(func() { _ = d.Stop(context.Background()) })

			req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(httpPort)+"/", nil)
			req.Host = "app.test"
			var resp *http.Response
			deadline := time.Now().Add(5 * time.Second)
			for {
				resp, err = http.DefaultClient.Do(req)
				if err == nil || time.Now().After(deadline) {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err != nil {
				t.Fatalf("plain request: %v", err)
			}
			body := readAll(resp)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || body != "app ok" {
				t.Errorf("plain HTTP on the inherited socket = %d %q, want 200 \"app ok\"", resp.StatusCode, body)
			}
		})
	}
}

// inheritedListener opens a loopback listener and returns a duplicate
// descriptor for it, the way systemd passes a socket to the control plane.
func inheritedListener(t *testing.T) (int, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	t.Cleanup(func() { _ = f.Close() })
	return int(f.Fd()), port
}
