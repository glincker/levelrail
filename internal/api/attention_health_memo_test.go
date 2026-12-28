package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
)

type countingProtection struct {
	BackupProtection
	calls int
}

func (c *countingProtection) Health(context.Context) ([]backup.ResourceHealth, error) {
	c.calls++
	return nil, nil
}

func TestBackupHealthMemo(t *testing.T) {
	fake := &countingProtection{}
	rt := &Router{backupProtection: fake}
	ctx := withBackupHealthMemo(context.Background())
	for range 3 {
		if _, err := rt.backupHealth(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if fake.calls != 1 {
		t.Fatalf("one compute made %d calls", fake.calls)
	}
	if _, err := rt.backupHealth(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.backupHealth(withBackupHealthMemo(context.Background())); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 3 {
		t.Fatalf("memo leaked across requests: %d calls", fake.calls)
	}
}
