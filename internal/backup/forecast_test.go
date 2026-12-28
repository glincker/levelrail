package backup

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestGrowthPerDay(t *testing.T) {
	slope, span := growthPerDay([]store.BackupSizeSample{
		{Day: "2026-01-01", Bytes: 100}, {Day: "2026-01-05", Bytes: 500}, {Day: "2026-01-11", Bytes: 1100},
	})
	if span != 10 || slope < 99.9 || slope > 100.1 {
		t.Fatalf("growth = %v over %d days", slope, span)
	}
}
