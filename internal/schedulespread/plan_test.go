package schedulespread

import (
	"testing"
	"time"
)

func everyDay() uint64 { return 1<<Days - 1 }

func TestPlanSpreadsAndIsStable(t *testing.T) {
	items := []Item{
		{ID: "a", Group: "a", Minute: 180, Mask: everyDay(), Candidates: []int{180, 185, 190}},
		{ID: "b", Group: "b", Minute: 180, Mask: everyDay(), Candidates: []int{180, 185, 190}},
		{ID: "c", Group: "c", Minute: 180, Mask: everyDay(), Candidates: []int{180, 185, 190}},
	}
	moves, noRoom := Plan(items, 2)
	if _, moved := moves["a"]; len(moves) != 2 || len(noRoom) != 0 || moved {
		t.Fatalf("moves = %v, noRoom = %v", moves, noRoom)
	}
	for i := range items {
		if to, ok := moves[items[i].ID]; ok {
			items[i].Minute = to
		}
	}
	if again, _ := Plan(items, 2); len(again) != 0 || len(Crowded(items, 2)) != 0 {
		t.Fatalf("second run moved %v", again)
	}
}

func TestPlanKeepsOrderAndReportsNoRoom(t *testing.T) {
	items := []Item{
		{ID: "a", Group: "x", Minute: 180, Mask: everyDay()},
		{ID: "b", Group: "db", Minute: 180, Mask: everyDay(), Candidates: []int{200}},
		{ID: "restart", Group: "db", Minute: 190, Mask: everyDay()},
	}
	moves, noRoom := Plan(items, 2)
	if len(moves) != 0 || len(noRoom) != 1 || noRoom[0] != "b" {
		t.Fatalf("moves = %v, noRoom = %v", moves, noRoom)
	}
}

func TestShiftStaysOnItsDayAcrossZones(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data")
	}
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// 03:00 Berlin is 01:00 UTC in summer.
	got, ok := Shift("0 3 * * *", berlin, time.UTC, now, 80)
	if !ok || got != "20 3 * * *" {
		t.Fatalf("shift = %q %v", got, ok)
	}
	// 23:30 Berlin is 21:30 UTC, so 23:00 UTC would be 01:00 the next day there.
	if _, ok := Shift("30 23 * * 1", berlin, time.UTC, now, 23*60); ok {
		t.Fatal("moved past midnight")
	}
	// At 02:00 a move from 03:00 to 01:00 would skip today's run.
	early := time.Date(2026, 6, 10, 2, 0, 0, 0, time.UTC)
	if _, ok := Shift("0 3 * * *", time.UTC, time.UTC, early, 60); ok {
		t.Fatal("skipped a run")
	}
	if !ZoneDrifts(berlin, time.UTC, now) || ZoneDrifts(time.UTC, time.UTC, now) {
		t.Fatal("zone drift")
	}
	if _, _, ok := Plain("*/5 3 * * *"); ok {
		t.Fatal("a step is not plain")
	}
}

func TestPlanMoveIsSafeWhenTheOtherRowIsLeftOut(t *testing.T) {
	// Both could move later together, but restart alone would then run before the backup.
	items := []Item{
		{ID: "0", Group: "x", Minute: 180, Mask: everyDay()},
		{ID: "1", Group: "y", Minute: 190, Mask: everyDay()},
		{ID: "backup", Group: "db", Minute: 180, Mask: everyDay(), Candidates: []int{200}},
		{ID: "restart", Group: "db", Minute: 190, Mask: everyDay(), Candidates: []int{185, 210}},
	}
	moves, _ := Plan(items, 2)
	orig := map[string]int{"backup": 180, "restart": 190}
	for id, to := range moves {
		for other, at := range orig {
			if other != id && (to < at) != (orig[id] < at) {
				t.Fatalf("%s to %d passes %s, which may stay at %d", id, to, other, at)
			}
		}
	}
}

func TestNewYorkHostNeverRunsAUTCBackupTwice(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	// 21:45 in New York is 01:45 UTC, so 01:30 UTC has passed while 03:00 UTC has not.
	now := time.Date(2026, 6, 10, 21, 45, 0, 0, ny)
	if SameDay("0 3 * * *", "30 1 * * *", time.UTC, now) {
		t.Fatal("moving 03:00 to 01:30 UTC would skip tonight's run")
	}
	if got, ok := Shift("0 3 * * *", time.UTC, ny, now, 21*60+30); ok {
		t.Fatalf("shift = %q", got)
	}
}
