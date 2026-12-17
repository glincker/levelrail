package netguard_test

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestTrustRootsKeepSystemRoots(t *testing.T) {
	caPEM, _ := testCA(t)
	s := netguard.NewTrustStore()
	if s.Roots() != nil {
		t.Fatal("no anchors should mean the system default (nil pool)")
	}
	if _, err := s.Set(caPEM); err != nil {
		t.Fatal(err)
	}
	want, err := x509.SystemCertPool()
	if err != nil {
		t.Skip("no system pool on this platform")
	}
	b, _ := pem.Decode(caPEM)
	c, _ := x509.ParseCertificate(b.Bytes)
	want.AddCert(c)
	if !s.Roots().Equal(want) {
		t.Fatal("merged pool must be the system roots plus the anchor")
	}
}

func TestTrustRootsRefuseNonCA(t *testing.T) {
	_, leaf := testCA(t)
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Certificate[0]})
	s := netguard.NewTrustStore()
	if _, err := s.Set(leafPEM); !errors.Is(err, netguard.ErrNotCA) {
		t.Fatalf("Set(leaf) error = %v, want ErrNotCA", err)
	}
	if s.Generation() != 0 || s.Roots() != nil {
		t.Fatal("a refused bundle must keep the previous pool")
	}
}

func TestTrustRootsHotSwapTransport(t *testing.T) {
	caPEM, leaf := testCA(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()

	s := netguard.NewTrustStore()
	client := s.Wrap(&http.Client{})
	get := func() error {
		resp, err := client.Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	if get() == nil {
		t.Fatal("unknown CA must fail before it is trusted")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if i%2 == 0 {
					_, _ = s.Set(caPEM)
				} else {
					_ = get()
				}
			}
		}(i)
	}
	wg.Wait()
	if _, err := s.Set(caPEM); err != nil {
		t.Fatal(err)
	}
	if err := get(); err != nil {
		t.Fatalf("trusted CA must verify without a restart: %v", err)
	}
	if _, err := s.Set(nil); err != nil {
		t.Fatal(err)
	}
	client.CloseIdleConnections()
	if get() == nil {
		t.Fatal("a removed CA must stop verifying")
	}
}

func TestTrustRootsBundleFileAndBuildEnv(t *testing.T) {
	caPEM, _ := testCA(t)
	s := netguard.NewTrustStore()
	path := filepath.Join(t.TempDir(), "trust", "ca-bundle.pem")
	if _, err := s.Set(caPEM); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteBundle(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil || !strings.Contains(string(b), strings.TrimSpace(string(caPEM))) {
		t.Fatalf("bundle file must hold the anchor: %v", err)
	}
	if s.BuildEnv() != nil {
		t.Fatal("no gate means no injection")
	}
	on := true
	s.SetBuildGate(func() bool { return on })
	if env := s.BuildEnv(); len(env) != 2 || env[0] != "SSL_CERT_FILE="+path || env[1] != "GIT_SSL_CAINFO="+path {
		t.Fatalf("BuildEnv() = %v", env)
	}
	on = false
	if s.BuildEnv() != nil {
		t.Fatal("the live setting must turn injection off")
	}
	on = true
	_ = os.Remove(path)
	if s.BuildEnv() != nil {
		t.Fatal("a missing bundle file must not be injected")
	}
	if err := s.WriteBundle(path); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteBundle(filepath.Join(path, "under-a-file", "x.pem")); err == nil || s.BuildEnv() != nil {
		t.Fatal("a failed write must clear the recorded bundle")
	}
}

// Git fetches use the guarded client and monitor checks use Roots; both must accept the operator's CA.
func TestTrustRootsOnGuardedClientAndRawHandshake(t *testing.T) {
	t.Setenv("LR_TEST_ALLOW_PRIVATE", "true")
	caPEM, leaf := testCA(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()

	s := netguard.NewTrustStore()
	client := s.Wrap(netguard.NewClientAllowing("LR_TEST_ALLOW_PRIVATE", "LR_TEST_ALLOW_PRIVATE"))
	if _, err := s.Set(caPEM); err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("guarded client must trust the CA: %v", err)
	}
	_ = resp.Body.Close()
	conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12, RootCAs: s.Roots()})
	if err != nil {
		t.Fatalf("handshake with Roots(): %v", err)
	}
	_ = conn.Close()
}
