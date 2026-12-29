package diskhistory

import (
	"math"
	"time"
)

// Defaults from the storage page spec: fit the last 30 days, and stay
// hidden until a week of data exists so the number is never a guess.
const (
	DefaultWindowDays = 30
	DefaultMinDays    = 7
	secondsPerDay     = 24 * 60 * 60
	maxForecastDays   = 36500.0
	// Two standard errors either side of the slope, about a 95% band.
	rangeStdErrors = 2.0
)

// Result is a days-until-full estimate with its range and the days of data behind it.
type Result struct {
	DaysUntilFull float64
	SoonestDays   float64
	// LatestDays is nil when the spread allows for no growth at all.
	LatestDays *float64
	BasisDays  int
	// rate and spread are bytes per day, uncapped, for scoring past forecasts.
	rate, spread float64
}

// Forecast fits used bytes over the last DefaultWindowDays with least squares.
// It returns nil when under DefaultMinDays of data exists or usage is not growing.
func Forecast(samples []Sample) *Result {
	return ForecastWith(samples, DefaultWindowDays, DefaultMinDays)
}

// ForecastWith is Forecast with explicit window and minimum day counts.
func ForecastWith(samples []Sample, windowDays, minDays int) *Result {
	usable := make([]Sample, 0, len(samples))
	for _, s := range samples {
		if s.TotalBytes > 0 {
			usable = append(usable, s)
		}
	}
	if len(usable) < 2 {
		return nil
	}
	latest := usable[0].At
	for _, s := range usable {
		if s.At.After(latest) {
			latest = s.At
		}
	}
	cutoff := latest.Add(-time.Duration(windowDays) * 24 * time.Hour)
	var win []Sample
	days := map[string]struct{}{}
	for _, s := range usable {
		if s.At.Before(cutoff) {
			continue
		}
		win = append(win, s)
		days[s.At.UTC().Format("2006-01-02")] = struct{}{}
	}
	if len(days) < minDays || len(win) < 2 {
		return nil
	}
	origin := win[0].At
	for _, s := range win {
		if s.At.Before(origin) {
			origin = s.At
		}
	}
	var n, sx, sy, sxx, sxy float64
	var free int64
	for _, s := range win {
		x := s.At.Sub(origin).Seconds() / secondsPerDay
		y := float64(s.TotalBytes - s.FreeBytes)
		n++
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
		if s.At.Equal(latest) {
			free = s.FreeBytes
		}
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return nil
	}
	slope := (n*sxy - sx*sy) / den
	if slope <= 0 {
		return nil
	}
	daysAt := func(rate float64) float64 { return math.Min(float64(free)/rate, maxForecastDays) }
	spread := rangeStdErrors * slopeStdErr(win, origin, slope, (sy-slope*sx)/n, den/n)
	res := &Result{DaysUntilFull: daysAt(slope), SoonestDays: daysAt(slope + spread), BasisDays: len(days), rate: slope, spread: spread}
	if slope > spread {
		latestDays := daysAt(slope - spread)
		res.LatestDays = &latestDays
	}
	return res
}

// slopeStdErr is the standard error of the fitted slope; sxx is the centred sum of squares of x.
func slopeStdErr(win []Sample, origin time.Time, slope, intercept, sxx float64) float64 {
	if len(win) < 3 {
		return 0
	}
	var sse float64
	for _, s := range win {
		x := s.At.Sub(origin).Seconds() / secondsPerDay
		r := float64(s.TotalBytes-s.FreeBytes) - intercept - slope*x
		sse += r * r
	}
	return math.Sqrt(sse / float64(len(win)-2) / sxx)
}

// BasisDays counts the distinct UTC days that have a sample.
func BasisDays(samples []Sample) int {
	days := map[string]struct{}{}
	for _, s := range samples {
		days[s.At.UTC().Format("2006-01-02")] = struct{}{}
	}
	return len(days)
}
