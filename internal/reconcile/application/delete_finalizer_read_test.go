package application

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type unlistableTeardowns struct{ *store.DB }

func (unlistableTeardowns) ListPendingTeardowns(context.Context) ([]store.PendingTeardown, error) {
	return nil, errors.New("read failed")
}

func TestDeleteFinalizer_UnreadableTombstoneIsKept(t *testing.T) {
	ctx := context.Background()
	db := newFinalizerStore(t)
	rt := newFakeRuntime(0)
	f := NewDeleteFinalizer(unlistableTeardowns{db}, func(string) (docker.Runtime, error) { return rt, nil }, nil)
	if err := f.Begin(ctx, "web", ""); err != nil {
		t.Fatalf("Begin() error = %v", err)
	}
	if err := f.Finalize(ctx, "web", ""); err == nil {
		t.Fatal("Finalize() error = nil, want the list failure")
	}
	if got := pendingNames(t, db); len(got) != 1 {
		t.Fatalf("tombstones = %v, want web kept", got)
	}
}

type unreadableService struct{ *store.DB }

func (unreadableService) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("read failed")
}

func TestDeleteFinalizer_BeginFailsOnUnreadableService(t *testing.T) {
	db := newFinalizerStore(t)
	f := NewDeleteFinalizer(unreadableService{db}, nil, nil)
	if err := f.Begin(context.Background(), "web", ""); err == nil {
		t.Fatal("Begin() error = nil, want the read failure")
	}
	if got := pendingNames(t, db); len(got) != 0 {
		t.Fatalf("tombstones = %v, want none", got)
	}
}
