package statuspage

import (
	"context"
	"testing"
)

func TestArchiveDaysUsesLiveSetting(t *testing.T) {
	s := &Service{}
	if got := s.archiveDays(context.Background()); got != UptimeDays {
		t.Fatalf("unset = %d, want %d", got, UptimeDays)
	}
	s.SetHistoryDays(func(context.Context) int { return 7 })
	if got := s.archiveDays(context.Background()); got != 7 {
		t.Fatalf("live = %d, want 7", got)
	}
}
