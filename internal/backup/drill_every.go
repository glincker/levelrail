package backup

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// DefaultDatabaseDrillEvery is the cadence applied when a drill schedule is turned on without a value.
const DefaultDatabaseDrillEvery = 7 * 24 * time.Hour

// MaxDrillEveryHours bounds a per-database cadence to one year, the same ceiling as the global interval setting.
const MaxDrillEveryHours = 8760

// DrillEveryOff is the textual form of a disabled cadence.
const DrillEveryOff = "off"

// ParseDrillEvery turns "off", "12h" or "7d" into hours; 0 means off.
func ParseDrillEvery(s string) (int, error) {
	// ref: 928c8e931d77
	s = strings.ToLower(strings.TrimSpace(s))
	if s == DrillEveryOff {
		return 0, nil
	}
	if len(s) < 2 {
		return 0, fmt.Errorf("every must be off, Nh or Nd, got %q", s)
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n < 1 {
		return 0, fmt.Errorf("every must be off, Nh or Nd, got %q", s)
	}
	switch s[len(s)-1] {
	case 'h':
	case 'd':
		n *= 24
	default:
		return 0, fmt.Errorf("every must be off, Nh or Nd, got %q", s)
	}
	if n > MaxDrillEveryHours {
		return 0, fmt.Errorf("every must be at most %d hours", MaxDrillEveryHours)
	}
	return n, nil
}

// FormatDrillEvery is the inverse of ParseDrillEvery.
func FormatDrillEvery(hours int) string {
	switch {
	case hours <= 0:
		return DrillEveryOff
	case hours%24 == 0:
		return strconv.Itoa(hours/24) + "d"
	default:
		return strconv.Itoa(hours) + "h"
	}
}

// DatabaseDrillSchedules is the optional store surface for per-database cadence and trend trimming.
type DatabaseDrillSchedules interface {
	GetDatabaseDrillSchedule(ctx context.Context, name string) (store.DatabaseDrillSchedule, bool, error)
	TrimDatabaseDrills(ctx context.Context, keep int) (int64, error)
}

// databaseInterval resolves the cadence for one database: its own schedule wins over the global interval.
func (s *DrillScheduler) databaseInterval(ctx context.Context, name string) (time.Duration, error) {
	ds, ok := s.Store.(DatabaseDrillSchedules)
	if !ok {
		return s.interval(), nil
	}
	sc, found, err := ds.GetDatabaseDrillSchedule(ctx, name)
	if err != nil {
		return 0, err
	}
	if !found {
		return s.interval(), nil
	}
	return time.Duration(sc.EveryHours) * time.Hour, nil
}

// trimTrend caps the stored per-database drill trend to TrendKeepFn results.
func (s *DrillScheduler) trimTrend(ctx context.Context) error {
	ds, ok := s.Store.(DatabaseDrillSchedules)
	if !ok || s.TrendKeepFn == nil {
		return nil
	}
	if _, err := ds.TrimDatabaseDrills(ctx, s.TrendKeepFn()); err != nil {
		return fmt.Errorf("trim drill trend: %w", err)
	}
	return nil
}
