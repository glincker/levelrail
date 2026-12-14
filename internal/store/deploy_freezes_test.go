package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDeployFreezesRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	f := DeployFreeze{ID: "dfz_1", Name: "quarter end", Kind: FreezeKindWeekly, Weekdays: []int{5, 6}, StartTime: "22:00",
		DurationMinutes: 600, Timezone: "Europe/Berlin", Scope: FreezeScopeApps, Apps: []string{"web", "api"}, Enabled: true}
	if err := db.SaveDeployFreeze(ctx, f); err != nil {
		t.Fatal(err)
	}
	once := DeployFreeze{ID: "dfz_2", Name: "launch", Kind: FreezeKindOnce, Timezone: "UTC", Scope: FreezeScopeAll, Enabled: true,
		StartsAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), EndsAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	if err := db.SaveDeployFreeze(ctx, once); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployFreeze(ctx, DeployFreeze{ID: "dfz_3", Name: "launch", Kind: FreezeKindOnce, Timezone: "UTC", Scope: FreezeScopeAll}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	got, err := db.GetDeployFreeze(ctx, "dfz_1")
	if err != nil || len(got.Weekdays) != 2 || got.Apps[1] != "api" || got.Timezone != "Europe/Berlin" {
		t.Fatalf("round trip lost data: %+v %v", got, err)
	}
	list, err := db.ListDeployFreezes(ctx)
	if err != nil || len(list) != 2 || !list[1].EndsAt.IsZero() || !list[0].EndsAt.Equal(once.EndsAt) {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := db.DeleteDeployFreeze(ctx, "dfz_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDeployFreeze(ctx, "dfz_1"); !errors.Is(err, ErrDeployFreezeNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
