package hostpatch

import "time"

// WindowKey reports whether now falls inside a weekly window and names that
// occurrence, so a window runs once even across restarts. A window may cross midnight.
func WindowKey(now time.Time, loc *time.Location, days []time.Weekday, startHour, hours int) (string, bool) {
	// ref: e2b2eb0b63a3
	local := now.In(loc)
	for _, back := range []int{0, 1} {
		day := local.AddDate(0, 0, -back)
		start := time.Date(day.Year(), day.Month(), day.Day(), startHour, 0, 0, 0, loc)
		if local.Before(start) || !local.Before(start.Add(time.Duration(hours)*time.Hour)) {
			continue
		}
		for _, d := range days {
			if d == start.Weekday() {
				return start.Format("2006-01-02T15"), true
			}
		}
	}
	return "", false
}
