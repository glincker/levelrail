package hostpatch

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestSafetyBackupStopsAtFirstFailure(t *testing.T) {
	var ran []string
	err := SafetyBackup(context.Background(), []SafetyTarget{
		{Name: "cache", Skip: "no data on disk"},
		{Name: "a", HasTarget: true},
		{Name: "b", HasTarget: true},
		{Name: "c", HasTarget: true},
	}, func(_ context.Context, name string) error {
		ran = append(ran, name)
		if name == "b" {
			return errors.New("boom")
		}
		return nil
	})
	if err == nil || !slices.Equal(ran, []string{"a", "b"}) {
		t.Fatalf("ran = %v err = %v", ran, err)
	}
	if err := SafetyBackup(context.Background(), []SafetyTarget{{Name: "x"}}, nil); err == nil {
		t.Fatal("a database without a target must block")
	}
}
