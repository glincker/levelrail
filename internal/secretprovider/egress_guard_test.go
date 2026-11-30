package secretprovider

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestProviderPlainHTTPOnlyToLoopback(t *testing.T) {
	if err := selfHosted("http://infisical.example.com").Validate(); err == nil {
		t.Fatal("plain http to a remote host must be refused")
	}
	if err := selfHosted("http://127.0.0.1:8080").Validate(); err != nil {
		t.Fatalf("loopback http must still work: %v", err)
	}
	if _, _, err := NewResolver().endpoint(selfHosted("http://10.0.0.5")); err == nil {
		t.Fatal("a stored plain http remote base URL must be refused before use")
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
