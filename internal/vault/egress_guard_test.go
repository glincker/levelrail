package vault

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestVaultPlainHTTPPrivateNeedsAllowPrivate(t *testing.T) {
	for _, addr := range []string{"http://10.0.0.5:8200", "http://172.16.4.2:8200", "http://192.168.1.10:8200", "http://[fd12:3456::1]:8200"} {
		if _, err := guardedClient(addr, true, time.Second); err != nil {
			t.Fatalf("%s with private allowed must be accepted, got %v", addr, err)
		}
		if PlainHTTPWarning(addr) == "" {
			t.Fatalf("%s must carry a plain http warning", addr)
		}
		if _, err := guardedClient(addr, false, time.Second); !errors.Is(err, ErrInsecureAddress) {
			t.Fatalf("%s with private off must be refused, got %v", addr, err)
		}
	}
	for _, addr := range []string{"http://8.8.8.8:8200", "http://100.64.1.1:8200", "http://[fd00:ec2::254]"} {
		if _, err := guardedClient(addr, true, time.Second); !errors.Is(err, ErrInsecureAddress) {
			t.Fatalf("%s must need https even with private allowed, got %v", addr, err)
		}
	}
	// A hostname passes the scheme check and is held to the private rule at dial time.
	if HTTPDialAllowed(net.ParseIP("93.184.216.34")) || HTTPDialAllowed(net.ParseIP("fd00:ec2::254")) {
		t.Fatal("plain http must not dial a public or metadata address")
	}
	r := NewResolverWith(func(context.Context) Tunables { return Tunables{Timeout: time.Second, AllowPrivate: true} })
	srv, _ := countingServer(t, 0)
	cfg := store.VaultSettings{Address: srv.URL, AuthMethod: store.VaultAuthMethodToken}
	if _, err := r.Resolve(context.Background(), cfg, "static", "app", "k"); errors.Is(err, ErrInsecureAddress) {
		t.Fatalf("loopback http must still work, got %v", err)
	}
	if PlainHTTPWarning(srv.URL) != "" {
		t.Fatal("loopback http needs no warning")
	}
}

func TestVaultMetadataRangesBlocked(t *testing.T) {
	for _, ip := range []string{"100.100.100.200", "fd00:ec2::254"} {
		if !blockedIP(net.ParseIP(ip), true) || AddressRule(ip) == "" {
			t.Fatalf("%s must be blocked even with private allowed", ip)
		}
	}
	if !blockedIP(net.ParseIP("100.64.1.1"), false) {
		t.Fatal("shared address space must be blocked when private is off")
	}
	for _, ip := range []string{"10.0.0.5", "192.168.1.10", "100.64.1.1"} {
		if blockedIP(net.ParseIP(ip), true) {
			t.Fatalf("%s must stay reachable with private allowed", ip)
		}
	}
	r := NewResolverWith(func(context.Context) Tunables { return Tunables{Timeout: time.Second, AllowPrivate: true} })
	cfg := store.VaultSettings{Address: "https://100.100.100.200", AuthMethod: store.VaultAuthMethodToken}
	if _, err := r.Resolve(context.Background(), cfg, "static", "app", "k"); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("metadata address must be blocked at dial, got %v", err)
	}
}

func TestAWSLoginServerIDDefaultsToVaultHost(t *testing.T) {
	spec := AWSLoginSpec{Address: "https://vault.internal:8200", Role: "lr"}
	k := AWSCredentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secretexample"}
	body, err := signedIdentityRequest(context.Background(), spec, k, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(body["iam_request_headers"].(string))
	if !strings.Contains(string(raw), `"X-Vault-Aws-Iam-Server-Id":["vault.internal"]`) {
		t.Fatalf("server id must default to the vault host: %s", raw)
	}
}
