package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestNetworkDeviceTLSTarget(t *testing.T) {
	for _, tc := range []struct{ address, adminURL, want string }{
		{"192.168.1.1:8443", "https://192.168.1.1", "192.168.1.1:8443"},
		{"192.168.1.1", "https://router.lan:5001/ui", "router.lan:5001"},
		{"192.168.1.1", "https://router.lan", "router.lan:443"},
		{"192.168.1.1", "http://router.lan:8080", "192.168.1.1:443"},
		{"fd12::1", "", "[fd12::1]:443"},
	} {
		host, port := networkDeviceTLSTarget(store.NetworkDevice{Address: tc.address, AdminURL: tc.adminURL})
		if got := net.JoinHostPort(host, port); got != tc.want {
			t.Errorf("%q %q = %q, want %q", tc.address, tc.adminURL, got, tc.want)
		}
	}
}

func TestPeekNetworkDeviceCert(t *testing.T) {
	ctx := context.Background()
	dial := (&net.Dialer{}).DialContext
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	secure := httptest.NewTLSServer(ok)
	defer secure.Close()
	host, port, err := net.SplitHostPort(secure.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cert, err := peekNetworkDeviceCert(ctx, dial, host, port)
	if err != nil || !cert.Equal(secure.Certificate()) {
		t.Fatalf("cert = %v, err = %v", cert, err)
	}

	plain := httptest.NewServer(ok)
	defer plain.Close()
	host, port, err = net.SplitHostPort(plain.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peekNetworkDeviceCert(ctx, dial, host, port); !errors.Is(err, errNoDeviceTLS) {
		t.Fatalf("plain server err = %v, want errNoDeviceTLS", err)
	}
}
