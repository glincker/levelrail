package store

import (
	"context"
	"testing"
)

func TestSleepStackKeptOffFollowsTheTrait(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if off, err := db.SleepStackKeptOff(ctx); err != nil || off {
		t.Fatalf("a new install uses the default: off=%v err=%v", off, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO install_traits (name, value) VALUES ('sleep_stack', 'off')`); err != nil {
		t.Fatal(err)
	}
	if off, err := db.SleepStackKeptOff(ctx); err != nil || !off {
		t.Fatalf("off=%v err=%v", off, err)
	}
}
