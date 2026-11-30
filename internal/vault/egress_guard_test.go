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

func TestVaultPlainHTTPOnlyToLoopback(t *testing.T) {
	r := NewResolverWith(func(context.Context) Tunables { return Tunables{Timeout: time.Second, AllowPrivate: true} })
	cfg := store.VaultSettings{Address: "http://10.0.0.5:8200", AuthMethod: store.VaultAuthMethodToken}
	if _, err := r.Resolve(context.Background(), cfg, "static", "app", "k"); !errors.Is(err, ErrInsecureAddress) {
		t.Fatalf("plain http to a remote host must be refused, got %v", err)
	}
	srv, _ := countingServer(t, 0)
	cfg.Address = srv.URL
	if _, err := r.Resolve(context.Background(), cfg, "static", "app", "k"); errors.Is(err, ErrInsecureAddress) {
		t.Fatalf("loopback http must still work, got %v", err)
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
