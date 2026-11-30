package secretprovider

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vault"
)

func TestProviderPlainHTTPPrivateOnlySelfHosted(t *testing.T) {
	if err := selfHosted("http://127.0.0.1:8080").Validate(); err != nil {
		t.Fatalf("loopback http must still work: %v", err)
	}
	for _, base := range []string{"http://10.0.0.5", "http://172.16.0.9", "http://192.168.1.10:8080", "http://[fd12::5]"} {
		cfg := selfHosted(base)
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s must be accepted on a self-hosted URL: %v", base, err)
		}
		if _, _, err := NewResolver().endpoint(cfg); err != nil {
			t.Fatalf("%s must be usable: %v", base, err)
		}
		if len(cfg.Warnings()) != 1 {
			t.Fatalf("%s must carry a plain http warning", base)
		}
	}
	if err := selfHosted("http://8.8.8.8").Validate(); err == nil {
		t.Fatal("plain http to a public address must be refused")
	}
	// The default (not self-hosted) base is the allow-private-off case.
	r := NewResolver()
	r.defaultBase = map[string]string{TypeDoppler: "http://10.0.0.5"}
	if _, _, err := r.endpoint(Config{Type: TypeDoppler}); !errors.Is(err, ErrInsecureAddress) {
		t.Fatalf("plain http private without self-hosted must be refused, got %v", err)
	}
	if vault.HTTPDialAllowed(net.ParseIP("93.184.216.34")) {
		t.Fatal("a hostname resolving public must be refused at dial")
	}
}

func TestProviderMetadataRangesBlocked(t *testing.T) {
	for _, ip := range []string{"100.100.100.200", "fd00:ec2::254"} {
		if !blockedIP(net.ParseIP(ip), true) {
			t.Fatalf("%s must be blocked even for a self-hosted URL", ip)
		}
	}
	if blockedIP(net.ParseIP("10.0.0.5"), true) || !blockedIP(net.ParseIP("100.64.1.1"), false) {
		t.Fatal("private ranges must follow the self-hosted rule")
	}
}

func TestProviderPreviousTokenDroppedAfterGrace(t *testing.T) {
	mem := memSecrets{}
	st := Store{Secrets: mem}
	now := time.Now()
	cfg := Config{Name: "dp", Type: TypeDoppler, Project: "p", Environment: "e"}
	if _, err := st.Put(context.Background(), cfg, "old", time.Hour, now); err != nil {
		t.Fatal(err)
	}
	saved, err := st.Put(context.Background(), cfg, "new", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, prev, _ := st.Tokens(context.Background(), saved, now.Add(2*time.Hour)); prev != "" {
		t.Fatalf("previous token served after grace: %q", prev)
	}
	if ok, _ := mem.Exists(context.Background(), OwnerKey, prevPrefix+"DP"); ok {
		t.Fatal("previous token must be deleted after the grace window")
	}
}
