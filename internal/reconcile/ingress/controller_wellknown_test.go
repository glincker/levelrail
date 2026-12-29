package ingress

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type wellKnownStore struct{ *fakeStore }

func (wellKnownStore) ListAllWellKnownFiles(context.Context) ([]store.WellKnownFile, error) {
	return []store.WellKnownFile{{App: "web", Domain: "a.example.com", Kind: "security.txt", Content: "x"}}, nil
}

func TestWellKnownFiles(t *testing.T) {
	c := &Controller{store: wellKnownStore{&fakeStore{}}}
	got, err := c.wellKnownFiles(context.Background())
	if err != nil {
		t.Fatalf("wellKnownFiles() error = %v", err)
	}
	if len(got) != 1 || got[0].App != "web" || got[0].Host != "a.example.com" {
		t.Fatalf("wellKnownFiles() = %+v", got)
	}
	c.store = &fakeStore{}
	if got, err := c.wellKnownFiles(context.Background()); err != nil || got != nil {
		t.Fatalf("without the lister = %+v, %v, want nothing", got, err)
	}
}
