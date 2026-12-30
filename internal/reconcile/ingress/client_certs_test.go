package ingress

import (
	"context"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestClientCertHosts_UnreadableCARefusesTheDomain(t *testing.T) {
	c := &Controller{
		store:  &fakeStore{clientCerts: []store.DomainClientCert{{Domain: "a.example.com", CAPEM: "broken"}}},
		logger: slog.New(slog.DiscardHandler),
	}
	got, err := c.clientCertHosts(context.Background())
	if err != nil {
		t.Fatalf("clientCertHosts: %v", err)
	}
	if ca, ok := got["a.example.com"]; !ok || len(ca) != 0 {
		t.Fatalf("hosts = %v", got)
	}
}
