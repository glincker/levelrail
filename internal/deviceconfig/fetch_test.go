package deviceconfig

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPinnedFingerprintIsCheckedOnResumedSessions(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	good := certFingerprint(srv.Certificate().Raw)
	bad := "SHA256:" + strings.Repeat("0", 64)
	sessions := tls.NewLRUClientSessionCache(4)
	get := func(pin string) (resumed bool, err error) {
		c := httpClient(pin)
		c.Transport.(*http.Transport).TLSClientConfig.ClientSessionCache = sessions
		resp, err := c.Get(srv.URL)
		if err != nil {
			return false, err
		}
		defer func() { _ = resp.Body.Close() }()
		_, err = io.Copy(io.Discard, resp.Body)
		return resp.TLS.DidResume, err
	}

	if _, err := get(bad); err == nil {
		t.Fatal("a wrong pin was accepted on a full handshake")
	}
	if _, err := get(good); err != nil {
		t.Fatalf("matching pin: %v", err)
	}
	if resumed, err := get(good); err != nil || !resumed {
		t.Fatalf("second connection resumed = %v, err = %v, want a resumed session", resumed, err)
	}
	if _, err := get(bad); err == nil || !strings.Contains(err.Error(), "pinned fingerprint") {
		t.Fatalf("wrong pin on a resumed session: err = %v, want a pin mismatch", err)
	}
}
