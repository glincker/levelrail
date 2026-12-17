package domaindoctor

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNetTLSHonorsTrustedCAs(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	prev := TrustRoots
	t.Cleanup(func() { TrustRoots = prev })
	handshake := func() PeerCert {
		t.Helper()
		pc, err := NetTLS{}.Handshake(context.Background(), srv.Listener.Addr().String(), "example.com")
		if err != nil {
			t.Fatal(err)
		}
		return pc
	}
	if handshake().Verified {
		t.Fatal("untrusted certificate verified")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("bad CA PEM")
	}
	TrustRoots = func() *x509.CertPool { return pool }
	if pc := handshake(); !pc.Verified {
		t.Fatalf("trusted CA ignored: %s", pc.VerifyError)
	}
}
