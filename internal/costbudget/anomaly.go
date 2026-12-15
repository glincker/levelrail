package costbudget

import (
	"sort"
)

// TotalKey names the all-apps series in anomaly results.
const TotalKey = "total"

// minHistoryDays is the fewest earlier days a series needs before it is judged.
const minHistoryDays = 3

// AnomalyOptions are the live thresholds.
type AnomalyOptions struct {
	// Multiplier is how many times the baseline today must exceed. 0 or less turns detection off.
	Multiplier float64
	// MinAmount is the smallest absolute daily cost worth an alert.
	MinAmount float64
	// BaselineDays is how many days before the judged day form the median baseline.
	BaselineDays int
}

// Anomaly is one series whose day cost jumped over its trailing baseline.
type Anomaly struct {
	Key      string  `json:"key"`
	Day      string  `json:"day"`
	Baseline float64 `json:"baseline"`
	Today    float64 `json:"today"`
	Ratio    float64 `json:"ratio"`
	// Driver is the app that grew most against its own baseline; for an app series it is the app itself.
	Driver      string  `json:"driver"`
	DriverDelta float64 `json:"driver_delta"`
}

// DetectAnomalies judges the last element of each series (oldest first, one value per
// day, all the same length) against the median of the days before it. The series
// keyed TotalKey is added from the sum of the others.
func DetectAnomalies(day string, series map[string][]float64, o AnomalyOptions) []Anomaly {
	// ref: 3951346da7d1
	if o.Multiplier <= 0 || o.BaselineDays < minHistoryDays {
		return nil
	}
	all := withTotal(series)
	growth := map[string]float64{}
	var out []Anomaly
	for key, vals := range all {
		base, today, ok := baselineOf(vals, o.BaselineDays)
		if !ok {
			continue
		}
		if key != TotalKey {
			growth[key] = today - base
		}
		if base <= 0 || today < o.MinAmount || today < base*o.Multiplier {
			continue
		}
		out = append(out, Anomaly{Key: key, Day: day, Baseline: base, Today: today, Ratio: today / base, Driver: key, DriverDelta: today - base})
	}
	for i := range out {
		if out[i].Key != TotalKey {
			continue
		}
		out[i].Driver, out[i].DriverDelta = "", 0
		for app, g := range growth {
			if g > out[i].DriverDelta || (g == out[i].DriverDelta && out[i].Driver != "" && app < out[i].Driver) {
				out[i].Driver, out[i].DriverDelta = app, g
			}
		}
		if out[i].Driver == "" {
			out[i].Driver = TotalKey
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Key == TotalKey || out[j].Key == TotalKey {
			return out[i].Key == TotalKey && out[j].Key != TotalKey
		}
		if out[i].Ratio != out[j].Ratio {
			return out[i].Ratio > out[j].Ratio
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// DetectRecent judges each of the last n days against its own trailing baseline, newest first.
func DetectRecent(days []string, series map[string][]float64, o AnomalyOptions, n int) []Anomaly {
	var out []Anomaly
	for k := 0; k < n && k < len(days); k++ {
		end := len(days) - k
		cut := make(map[string][]float64, len(series))
		for key, vals := range series {
			if len(vals) >= end {
				cut[key] = vals[:end]
			}
		}
		out = append(out, DetectAnomalies(days[end-1], cut, o)...)
	}
	return out
}

func withTotal(series map[string][]float64) map[string][]float64 {
	all := make(map[string][]float64, len(series)+1)
	var total []float64
	for k, v := range series {
		all[k] = v
		if total == nil {
			total = make([]float64, len(v))
		}
		for i := range v {
			if i < len(total) {
				total[i] += v[i]
			}
		}
	}
	if total != nil {
		all[TotalKey] = total
	}
	return all
}

// baselineOf returns the median of up to window days before the last value.
func baselineOf(vals []float64, window int) (base, today float64, ok bool) {
	if len(vals) < minHistoryDays+1 {
		return 0, 0, false
	}
	today = vals[len(vals)-1]
	hist := vals[:len(vals)-1]
	if len(hist) > window {
		hist = hist[len(hist)-window:]
	}
	c := append([]float64(nil), hist...)
	sort.Float64s(c)
	mid := len(c) / 2
	if len(c)%2 == 0 {
		return (c[mid-1] + c[mid]) / 2, today, true
	}
	return c[mid], today, true
}
