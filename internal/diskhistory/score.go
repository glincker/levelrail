package diskhistory

import (
	"math"
	"slices"
	"time"
)

// DefaultScoreHorizonDays is how far ahead each past forecast is checked.
const DefaultScoreHorizonDays = 7

// TrackRecord compares past forecasts with what the disk then did.
type TrackRecord struct {
	HorizonDays int
	Checks      int
	// WithinRange counts forecasts whose growth range held the real growth.
	WithinRange       int
	MeanAbsErrorBytes int64
}

// Score reruns the forecast as of each past day that has a sample horizonDays later.
// Days with no fill date are not scored. It returns nil when nothing could be checked.
func Score(samples []Sample, windowDays, minDays, horizonDays int) *TrackRecord {
	// ref: acd1e87d2cc7
	sorted := slices.Clone(samples)
	slices.SortFunc(sorted, func(a, b Sample) int { return a.At.Compare(b.At) })
	// The last sample of each day, with its position in sorted.
	last := map[string]int{}
	for i, s := range sorted {
		if s.TotalBytes > 0 {
			last[s.At.UTC().Format(time.DateOnly)] = i
		}
	}
	res := &TrackRecord{HorizonDays: horizonDays}
	var sumErr float64
	for _, i := range last {
		from := sorted[i]
		j, ok := last[from.At.UTC().AddDate(0, 0, horizonDays).Format(time.DateOnly)]
		if !ok || from.FreeBytes <= 0 {
			continue
		}
		f := ForecastWith(sorted[:i+1], windowDays, minDays)
		if f == nil || f.DaysUntilFull <= 0 || f.SoonestDays <= 0 {
			continue
		}
		to := sorted[j]
		elapsed := to.At.Sub(from.At).Seconds() / secondsPerDay
		free := float64(from.FreeBytes)
		low := 0.0
		if f.LatestDays != nil && *f.LatestDays > 0 {
			low = free / *f.LatestDays * elapsed
		}
		grew := float64((to.TotalBytes - to.FreeBytes) - (from.TotalBytes - from.FreeBytes))
		res.Checks++
		if grew >= low && grew <= free/f.SoonestDays*elapsed {
			res.WithinRange++
		}
		sumErr += math.Abs(grew - free/f.DaysUntilFull*elapsed)
	}
	if res.Checks == 0 {
		return nil
	}
	res.MeanAbsErrorBytes = int64(sumErr / float64(res.Checks))
	return res
}
