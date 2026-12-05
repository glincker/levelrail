package store

import (
	"context"
	"errors"
	"testing"
)

func TestSleepScheduleNameUniquePerCreator(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	add := func(id, principal string) error {
		return db.CreateSleepSchedule(ctx, SleepSchedule{ID: id, Name: "nights", PrincipalType: PrincipalTypeUser, PrincipalID: principal})
	}
	if err := add("a", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := add("b", "u2"); err != nil {
		t.Fatalf("another creator: %v", err)
	}
	if err := add("c", "u1"); !errors.Is(err, ErrSleepScheduleExists) {
		t.Fatalf("same creator = %v", err)
	}
}
