package prpreview

import "testing"

func TestSummarizeIdle(t *testing.T) {
	mem, hours := 100.0, 2.0
	got := SummarizeIdle([]IdleService{
		{Sleeping: true, IdleMinutes: 30, MemoryBytes: &mem, GiBHours7d: &hours},
		{Sleeping: false, IdleMinutes: 30, MemoryBytes: &mem},
	})
	if got.Asleep || got.FreedBytes != 100 || got.GiBHours7d == nil || *got.GiBHours7d != 2 {
		t.Fatalf("unexpected summary %+v", got)
	}
	if empty := SummarizeIdle(nil); empty.Asleep || empty.GiBHours7d != nil {
		t.Fatalf("empty summary %+v", empty)
	}
}
