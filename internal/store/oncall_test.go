package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOnCallSchedulesRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	s := OnCallSchedule{ID: "oc_1", Name: "core", Timezone: "UTC", Handoff: "weekly", HandoffWeekday: 1, HandoffTime: "09:00",
		StartDate: "2026-01-05", Enabled: true, Members: []OnCallMember{{UserID: "ann"}, {UserID: "bob", ChannelID: "ch1"}},
		Steps: []OnCallStep{{AfterMinutes: 0, Target: "oncall"}, {AfterMinutes: 15, Target: "next"}}}
	if err := db.SaveOnCallSchedule(ctx, s); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	if err := db.AddOnCallOverride(ctx, "oc_1", OnCallOverride{ID: "ov_1", UserID: "zed", StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetOnCallSchedule(ctx, "oc_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Members) != 2 || got.Members[1].ChannelID != "ch1" || len(got.Steps) != 2 || len(got.Overrides) != 1 {
		t.Fatalf("round trip lost data: %+v", got)
	}
	if err := db.DeleteOnCallOverride(ctx, "oc_1", "ov_1"); err != nil {
		t.Fatal(err)
	}
	since := time.Now().UTC()
	if sent, _ := db.StepSent(ctx, "oc_1", "r1", since, 0); sent {
		t.Fatal("step reported sent before marking")
	}
	if err := db.MarkStepSent(ctx, "oc_1", "r1", since, 0, since); err != nil {
		t.Fatal(err)
	}
	if sent, _ := db.StepSent(ctx, "oc_1", "r1", since, 0); !sent {
		t.Fatal("step not remembered")
	}
	if err := db.DeleteOnCallSchedule(ctx, "oc_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetOnCallSchedule(ctx, "oc_1"); !errors.Is(err, ErrOnCallNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}
