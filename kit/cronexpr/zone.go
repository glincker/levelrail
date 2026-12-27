package cronexpr

import (
	"fmt"
	"time"
)

// LoadZone resolves an IANA zone name. Empty returns nil (UTC); "Local" is
// rejected because it would depend on the server's own clock setting.
func LoadZone(name string) (*time.Location, error) {
	// ref: 82dfff67f378
	if name == "" {
		return nil, nil
	}
	if name == "Local" {
		return nil, fmt.Errorf("cronexpr: unknown time zone %q", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("cronexpr: unknown time zone %q", name)
	}
	return loc, nil
}

// NextIn is Next on loc's wall clock; a nil loc is plain UTC Next.
func NextIn(schedule *Schedule, after time.Time, loc *time.Location) time.Time {
	if loc == nil {
		return schedule.Next(after)
	}
	return NextInLocation(schedule, after, loc)
}
