package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"
)

// A trust store wrapped client must keep tls_skip_verify and the SNI override working.
func TestCheck_SkipVerifyThroughTrustWrappedTransport(t *testing.T) {
	var gotHost string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "https://")
	store := netguard.NewTrustStore()

	plain := store.Wrap(&http.Client{})
	if err := New(plain, nil, Limits{}).Check(context.Background(), Target{Addr: addr}, withTimeout(Config{Path: "/", Scheme: SchemeHTTPS})); err == nil {
		t.Fatal("a self-signed cert must still fail without tls_skip_verify")
	}
	if err := New(plain, nil, Limits{}).Check(context.Background(), Target{Addr: addr}, withTimeout(Config{Path: "/", Scheme: SchemeHTTPS, TLSSkipVerify: true})); err != nil {
		t.Fatalf("tls_skip_verify through the wrapper: %v", err)
	}
	trusted := store.Wrap(srv.Client())
	if err := New(trusted, nil, Limits{}).Check(context.Background(), Target{Addr: addr}, withTimeout(Config{Path: "/", Scheme: SchemeHTTPS, Host: "example.com"})); err != nil || gotHost != "example.com" {
		t.Fatalf("SNI override through the wrapper: err %v, host %q", err, gotHost)
	}
}
