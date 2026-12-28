package fssnapshot

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestOwnDataset(t *testing.T) {
	list := "tank\t/tank\ntank/vol\t/v/_data\ntank/p\t/p\ntank/p/c\t/p/c\n"
	if ds, ok := ownDataset(list, "/v/_data"); !ok || ds != "tank/vol" {
		t.Errorf("own = %q %v", ds, ok)
	}
	if _, ok := ownDataset(list, "/p"); ok {
		t.Error("a dataset with children must be refused")
	}
	if _, ok := ownDataset(list, "/tank/other"); ok {
		t.Error("a folder inside a dataset must be refused")
	}
}

func TestRollbackOnlyDestroysOwnNewerSnapshots(t *testing.T) {
	snaps := "d@lr-20260101-000000\nd@lr-20260102-000000\n"
	var ran []string
	tool := New()
	tool.run = func(_ context.Context, argv ...string) ([]byte, error) {
		if argv[1] == "list" {
			return []byte(snaps), nil
		}
		ran = argv
		return nil, nil
	}
	target := Target{Kind: KindZFS, Dataset: "d"}
	idle := func(context.Context) error { return nil }
	newer := []string{"lr-20260102-000000"}
	if _, err := tool.Rollback(context.Background(), target, "lr-20260101-000000", nil, idle); !errors.Is(err, ErrChanged) || ran != nil {
		t.Fatalf("a snapshot nobody agreed to lose: %v %v", err, ran)
	}
	busy := errors.New("in use")
	if _, err := tool.Rollback(context.Background(), target, "lr-20260101-000000", newer, func(context.Context) error { return busy }); !errors.Is(err, busy) || ran != nil {
		t.Fatalf("volume in use: %v %v", err, ran)
	}
	if _, err := tool.Rollback(context.Background(), target, "lr-20260101-000000", newer, idle); err != nil || !slices.Contains(ran, "-r") {
		t.Fatalf("rollback: %v %v", err, ran)
	}
	snaps += "d@manual\n"
	ran = nil
	if _, err := tool.Rollback(context.Background(), target, "lr-20260102-000000", nil, idle); !errors.Is(err, ErrNewerForeign) || ran != nil {
		t.Fatalf("foreign snapshot: %v %s", err, strings.Join(ran, " "))
	}
}
