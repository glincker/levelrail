package updatewindow

import (
	"testing"
	"time"
)

func at(h, m int) time.Time {
	return time.Date(2026, 1, 15, h, m, 0, 0, time.UTC)
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"no separator", "0200"},
		{"missing colon", "0200-0500"},
		{"hour too large", "24:00-05:00"},
		{"minute too large", "02:60-05:00"},
		{"negative hour", "-1:00-05:00"},
		{"non numeric", "ab:cd-05:00"},
		{"bad end", "02:00-xx:00"},
		{"empty end", "02:00-"},
		{"empty start", "-05:00"},
		{"same start and end", "02:00-02:00"},
		{"extra segment", "02:00-05:00-06:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.in); err == nil {
				t.Fatalf("Parse(%q) expected error", tc.in)
			}
		})
	}
}

func TestParseEmptyMeansAnyTime(t *testing.T) {
	for _, in := range []string{"", "   ", "\t"} {
		w, err := Parse(in)
		if err != nil {
			t.Fatalf("Parse(%q) error: %v", in, err)
		}
		for _, now := range []time.Time{at(0, 0), at(12, 30), at(23, 59)} {
			if !w.Open(now) {
				t.Errorf("Parse(%q) window closed at %v", in, now)
			}
		}
	}
}

func TestZeroValueIsAlwaysOpen(t *testing.T) {
	var w Window
	if !w.Open(at(3, 0)) || !w.Open(at(15, 0)) {
		t.Fatal("zero Window should be open at any time")
	}
}

func TestOpen(t *testing.T) {
	cases := []struct {
		name   string
		window string
		h, m   int
		want   bool
	}{
		{"same day start inclusive", "02:00-05:00", 2, 0, true},
		{"same day middle", "02:00-05:00", 3, 30, true},
		{"same day last minute", "02:00-05:00", 4, 59, true},
		{"same day end exclusive", "02:00-05:00", 5, 0, false},
		{"same day before", "02:00-05:00", 1, 59, false},
		{"same day after", "02:00-05:00", 12, 0, false},
		{"wrap start inclusive", "22:00-06:00", 22, 0, true},
		{"wrap before midnight", "22:00-06:00", 23, 59, true},
		{"wrap at midnight", "22:00-06:00", 0, 0, true},
		{"wrap early morning", "22:00-06:00", 5, 59, true},
		{"wrap end exclusive", "22:00-06:00", 6, 0, false},
		{"wrap daytime closed", "22:00-06:00", 12, 0, false},
		{"wrap just before start", "22:00-06:00", 21, 59, false},
		{"midnight end", "20:00-00:00", 23, 59, true},
		{"midnight end closed at midnight", "20:00-00:00", 0, 0, false},
		{"midnight start", "00:00-06:00", 0, 0, true},
		{"minute granularity", "02:15-02:45", 2, 30, true},
		{"minute granularity outside", "02:15-02:45", 2, 45, false},
		{"whitespace tolerated", "  02:00 - 05:00  ", 3, 0, true},
		{"single digit hour", "2:00-5:00", 3, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, err := Parse(tc.window)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.window, err)
			}
			if got := w.Open(at(tc.h, tc.m)); got != tc.want {
				t.Errorf("Open(%02d:%02d) = %v, want %v", tc.h, tc.m, got, tc.want)
			}
		})
	}
}

func TestOpenUsesTimesOwnLocation(t *testing.T) {
	w, err := Parse("02:00-05:00")
	if err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("UTC+9", 9*3600)
	// 18:00 UTC is 03:00 in UTC+9.
	now := time.Date(2026, 1, 15, 18, 0, 0, 0, time.UTC).In(loc)
	if !w.Open(now) {
		t.Error("expected open at 03:00 local time")
	}
	if w.Open(time.Date(2026, 1, 15, 3, 0, 0, 0, time.UTC).In(loc)) {
		t.Error("expected closed at 12:00 local time")
	}
}
