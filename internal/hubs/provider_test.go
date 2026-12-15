package hubs

import (
	"context"
	"testing"
)

type fakeProvider struct{ id string }

func (f fakeProvider) ID() string                          { return f.id }
func (f fakeProvider) Status(context.Context, bool) Status { return Status{ID: f.id, Status: StatusOK} }
func (fakeProvider) InventoryKinds() []string              { return []string{"zones"} }
func (fakeProvider) Sync(context.Context) error            { return ErrUnsupported }
func (fakeProvider) Drift(context.Context) (int, error)    { return 0, nil }

type revertingProvider struct{ fakeProvider }

func (revertingProvider) Revert(context.Context, string) error { return nil }
func (revertingProvider) StepUpActions() []string              { return []string{"revert"} }

func TestRegistryOrderAndCapabilities(t *testing.T) {
	r := NewRegistry()
	r.Register(revertingProvider{fakeProvider{"zeta"}})
	r.Register(fakeProvider{"alpha"})
	got := r.List()
	if len(got) != 2 || got[0].ID() != "alpha" || got[1].ID() != "zeta" {
		t.Fatalf("order: %v", got)
	}
	if p, ok := r.Get("alpha"); !ok || p.ID() != "alpha" {
		t.Fatal("known id not found")
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("unknown id found")
	}
	if _, ok := got[0].(Reverter); ok {
		t.Fatal("alpha must not be a Reverter")
	}
	if _, ok := got[1].(Reverter); !ok {
		t.Fatal("zeta must be a Reverter")
	}
	if s, ok := got[1].(StepUpActions); !ok || s.StepUpActions()[0] != "revert" {
		t.Fatal("zeta step-up actions missing")
	}
	if !SupportsKind(got[0], "zones") || SupportsKind(got[0], "x") {
		t.Fatal("kind support wrong")
	}
}
