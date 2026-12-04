package ingress

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestController_Reconcile_BasicAuth_StableConfigAcrossPasses(t *testing.T) {
	desired := store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Domains: []string{"a.example.com", "b.example.com", "open.example.com"},
	}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)
	st := &fakeStore{
		services: []store.DesiredService{desired},
		basicAuth: []store.DomainBasicAuth{
			{Domain: "a.example.com", Username: "operator"},
			{Domain: "b.example.com", Username: "operator"},
		},
	}
	keyA, keyB := store.DomainBasicAuthSecretsKey("a.example.com"), store.DomainBasicAuthSecretsKey("b.example.com")
	resolver := &fakePasswordResolver{passwords: map[string]string{keyA: "hunter2", keyB: "hunter2"}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithDomainBasicAuthSecrets(resolver))

	pass := func() []byte {
		t.Helper()
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		raw, err := json.Marshal(applier.lastCfg)
		if err != nil {
			t.Fatalf("marshal config: %v", err)
		}
		return raw
	}

	first := pass()
	for i := 2; i <= 3; i++ {
		if got := pass(); !bytes.Equal(first, got) {
			t.Fatalf("pass %d config differs from pass 1:\n%s\n%s", i, first, got)
		}
	}
	oldA := c.basicAuthHashes.entries["a.example.com"].hash

	resolver.passwords[keyA] = "rotated"
	if got := pass(); bytes.Equal(first, got) {
		t.Fatal("config unchanged after a password change")
	}
	newA := c.basicAuthHashes.entries["a.example.com"].hash
	if newA == oldA || bcrypt.CompareHashAndPassword([]byte(newA), []byte("rotated")) != nil {
		t.Errorf("hash after rotation does not verify against the new password")
	}

	st.basicAuth = st.basicAuth[:1]
	pass()
	if _, ok := c.basicAuthHashes.entries["b.example.com"]; ok || len(c.basicAuthHashes.entries) != 1 {
		t.Errorf("cache holds %d entries, want only the domain that still has basic auth", len(c.basicAuthHashes.entries))
	}
}
