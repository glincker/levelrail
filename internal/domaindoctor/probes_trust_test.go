package domaindoctor

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestNetTLSHonorsTrustedCAs(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	t.Cleanup(func() { _, _ = netguard.DefaultTrust.Set(nil) })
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
	if _, err := netguard.DefaultTrust.Set(ca); err != nil {
		t.Fatal(err)
	}
	if pc := handshake(); !pc.Verified {
		t.Fatalf("trusted CA ignored: %s", pc.VerifyError)
	}
}
