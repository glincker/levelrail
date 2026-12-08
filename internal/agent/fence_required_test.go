package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestDatabaseStartFenceIgnoresSettingAndRefusesOldAgent(t *testing.T) {
	ctx := docker.WithStartFence(context.Background(), "database:x:abc", 3)
	if _, _, err := newGRPCTransportWithCaps(nil, &capSet{}).fenceStamp(ctx); !errors.Is(err, ErrFenceUnsupported) {
		t.Fatalf("old agent: %v", err)
	}
	caps := &capSet{}
	caps.store([]string{CapFenceToken})
	token, target, err := newGRPCTransportWithCaps(nil, caps).fenceStamp(ctx)
	if err != nil || token != 3 || target != "database:x:abc" {
		t.Fatalf("stamp = %d %q %v", token, target, err)
	}
	book := NewFenceBook()
	if err := book.Admit(target, 3); err != nil {
		t.Fatal(err)
	}
	if err := book.Admit(target, 2); err == nil {
		t.Fatal("an older epoch was admitted")
	}
}
