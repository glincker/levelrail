package schedulespread

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

const minutesPerDay = 24 * 60

// Plain reads a five field expression with a fixed minute and hour. Steps, lists,
// ranges and macros are not plain, and are never moved.
func Plain(expr string) (minute, hour int, ok bool) {
	// ref: d1be5b652d40
	f := strings.Fields(expr)
	if len(f) != 5 {
		return 0, 0, false
	}
	m, errM := strconv.Atoi(f[0])
	h, errH := strconv.Atoi(f[1])
	if errM != nil || errH != nil || m < 0 || m > 59 || h < 0 || h > 23 {
		return 0, 0, false
	}
	return m, h, true
}

// PlainDaily reports a fixed time that runs every day.
func PlainDaily(expr string) bool {
	_, _, ok := Plain(expr)
	return ok && slices.Equal(strings.Fields(expr)[2:], []string{"*", "*", "*"})
}

// MinuteOf is t's minute of the day on zone's clock.
func MinuteOf(t time.Time, zone *time.Location) int {
	t = t.In(zone)
	return t.Hour()*60 + t.Minute()
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// SameDay reports that switching from old to next at now neither adds nor skips a run today.
func SameDay(old, next string, loc *time.Location, now time.Time) bool {
	a, errA := cronexpr.Parse(old)
	b, errB := cronexpr.Parse(next)
	if errA != nil || errB != nil {
		return false
	}
	x, y := cronexpr.NextInLocation(a, now, loc), cronexpr.NextInLocation(b, now, loc)
	return !x.IsZero() && !y.IsZero() && sameDate(x.In(loc), y.In(loc))
}

// Shift returns expr moved so its next start is at minute on ref's clock. Only the
// minute and hour change; the day of expr in its own zone never does.
func Shift(expr string, loc, ref *time.Location, now time.Time, minute int) (string, bool) {
	m, h, ok := Plain(expr)
	s, err := cronexpr.Parse(expr)
	if !ok || err != nil {
		return "", false
	}
	cur := cronexpr.NextInLocation(s, now, loc)
	if cur.IsZero() {
		return "", false
	}
	wall := h*60 + m + minute - MinuteOf(cur, ref)
	if wall < 0 || wall >= minutesPerDay {
		return "", false
	}
	f := strings.Fields(expr)
	f[0], f[1] = strconv.Itoa(wall%60), strconv.Itoa(wall/60)
	out := strings.Join(f, " ")
	n, err := cronexpr.Parse(out)
	if err != nil || !SameDay(expr, out, loc, now) || MinuteOf(cronexpr.NextInLocation(n, now, loc), ref) != minute {
		return "", false
	}
	return out, true
}

// Mask marks the days from today, on ref's calendar, on which expr starts.
func Mask(expr string, loc, ref *time.Location, now time.Time) uint64 {
	s, err := cronexpr.Parse(expr)
	if err != nil {
		return 0
	}
	n := now.In(ref)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	var mask uint64
	for t := cronexpr.NextInLocation(s, now, loc); !t.IsZero(); {
		r := t.In(ref)
		d := int(time.Date(r.Year(), r.Month(), r.Day(), 0, 0, 0, 0, time.UTC).Sub(today) / (24 * time.Hour))
		if d >= Days {
			break
		}
		mask |= 1 << d
		// One start per day decides the bit, so skip to the next day.
		t = cronexpr.NextInLocation(s, time.Date(r.Year(), r.Month(), r.Day(), 23, 59, 0, 0, ref), loc)
	}
	return mask
}

// ZoneDrifts reports that loc and ref change their offset to each other during the year.
func ZoneDrifts(loc, ref *time.Location, now time.Time) bool {
	diff := func(t time.Time) int {
		_, a := t.In(loc).Zone()
		_, b := t.In(ref).Zone()
		return a - b
	}
	first := diff(now)
	for month := 1; month < 12; month++ {
		if diff(now.AddDate(0, month, 0)) != first {
			return true
		}
	}
	return false
}
