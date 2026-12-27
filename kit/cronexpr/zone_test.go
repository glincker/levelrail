package cronexpr

import (
	"testing"
	"time"
)

func TestNextInAcrossDST(t *testing.T) {
	sched, err := Parse("30 2 * * *")
	if err != nil {
		t.Fatal(err)
	}
	loc, err := LoadZone("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, after, want string }{
		{"winter", "2026-01-10T12:00:00Z", "2026-01-11T01:30:00Z"},
		{"summer", "2026-07-10T12:00:00Z", "2026-07-11T00:30:00Z"},
		{"spring gap runs once", "2026-03-28T12:00:00Z", "2026-03-29T01:30:00Z"},
		{"day after spring gap", "2026-03-29T01:30:00Z", "2026-03-30T00:30:00Z"},
		{"fall repeat first", "2026-10-24T12:00:00Z", "2026-10-25T00:30:00Z"},
	} {
		after, _ := time.Parse(time.RFC3339, tc.after)
		if got := NextIn(sched, after, loc).UTC().Format(time.RFC3339); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestLoadZone(t *testing.T) {
	if loc, err := LoadZone(""); loc != nil || err != nil {
		t.Errorf("empty zone: got %v, %v", loc, err)
	}
	for _, bad := range []string{"Local", "Mars/Olympus"} {
		if _, err := LoadZone(bad); err == nil {
			t.Errorf("LoadZone(%q) accepted", bad)
		}
	}
}
