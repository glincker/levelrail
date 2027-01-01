package firstanswer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/store"
)

type scripted struct {
	statuses []string
	path     string
}

func (s *scripted) Run(_ context.Context, _ store.DesiredService, checks []store.SmokeCheck, _ time.Duration, _ string) deploysmoke.Report {
	s.path = checks[0].Path
	st := s.statuses[0]
	if len(s.statuses) > 1 {
		s.statuses = s.statuses[1:]
	}
	return deploysmoke.Report{Status: st, Message: "dial tcp 10.0.0.5:8080: connection refused"}
}

func fakeChecker(a Asker, start time.Time) *Checker {
	at := start
	return &Checker{
		Asker: a,
		Now:   func() time.Time { return at },
		Sleep: func(_ context.Context, d time.Duration) error { at = at.Add(d); return nil },
	}
}

func TestWaitResult(t *testing.T) {
	start := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	opts := Options{Timeout: 10 * time.Second, Interval: 3 * time.Second}
	tests := []struct {
		name     string
		statuses []string
		want     string
		took     int64
		attempts int
	}{
		{"answers after a wait", []string{store.SmokeSkipped, store.SmokeFailed, store.SmokePassed}, Answered, 6000, 3},
		{"never answers", []string{store.SmokeFailed}, NotAnswering, 0, 4},
		{"never asked", []string{store.SmokeSkipped}, NotChecked, 0, 4},
		{"later skip keeps failure", []string{store.SmokeFailed, store.SmokeSkipped}, NotAnswering, 0, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fakeChecker(&scripted{statuses: tt.statuses}, start)
			got := c.Wait(context.Background(), store.DesiredService{Name: "a", Port: 80}, nil, start, opts)
			if got.Status != tt.want || got.TookMs != tt.took || got.Attempts != tt.attempts || strings.Contains(got.Detail, "10.0.0.5") {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestWaitAsksLoginPath(t *testing.T) {
	for in, want := range map[string]string{"": "/", "/setup#x": "/setup", "//elsewhere": "/"} {
		a := &scripted{statuses: []string{store.SmokePassed}}
		fakeChecker(a, time.Now()).Wait(context.Background(), store.DesiredService{Port: 80}, &catalog.Access{Path: in}, time.Now(), Options{})
		if a.path != want {
			t.Errorf("path %q asked %q, want %q", in, a.path, want)
		}
	}
}

func TestWaitWithoutPortIsNotChecked(t *testing.T) {
	got := (&Checker{}).Wait(context.Background(), store.DesiredService{}, nil, time.Now(), Options{})
	if got.Status != NotChecked || got.Attempts != 0 {
		t.Fatalf("got %+v", got)
	}
}
