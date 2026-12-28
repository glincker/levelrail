package backup

import (
	"context"
	"math"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	forecastDayLayout = "2006-01-02"
	forecastWindow    = 90 * 24 * time.Hour
	forecastMinDays   = 7
	bytesPerTB        = 1e12
)

// SizeSampleStore is the persistence the forecast needs.
type SizeSampleStore interface {
	ListBackupObjectRows(ctx context.Context) ([]store.BackupObjectRow, error)
	SaveBackupSizeSample(ctx context.Context, s store.BackupSizeSample) error
	ListBackupSizeSamples(ctx context.Context, targetID, sinceDay string) ([]store.BackupSizeSample, error)
}

// ForecastPoint is the expected size and monthly price some days ahead.
type ForecastPoint struct {
	Days         int   `json:"days"`
	Bytes        int64 `json:"bytes"`
	MonthlyCents int64 `json:"monthly_cents"`
}

// Forecast is the growth of one target. Projections appear once a week of samples exists.
type Forecast struct {
	Bytes           int64                    `json:"bytes"`
	Objects         int64                    `json:"objects"`
	MonthlyCents    int64                    `json:"monthly_cents"`
	CentsPerTBMonth int                      `json:"cents_per_tb_month"`
	SampleDays      int                      `json:"sample_days"`
	BytesPerDay     int64                    `json:"bytes_per_day"`
	Projections     []ForecastPoint          `json:"projections"`
	History         []store.BackupSizeSample `json:"-"`
	DaysUntilFull   *int                     `json:"days_until_full,omitempty"`
}

func targetTotal(rows []store.BackupObjectRow, targetID string) (bytes, objects int64) {
	// ref: eb8981fd975a
	for _, r := range rows {
		if r.TargetID == targetID && r.Status == store.BackupStatusSucceeded {
			bytes += r.SizeBytes
			objects++
		}
	}
	return bytes, objects
}

// SampleTargetSizes records today's total of every listed target.
func SampleTargetSizes(ctx context.Context, st SizeSampleStore, targetIDs []string, now time.Time) error {
	rows, err := st.ListBackupObjectRows(ctx)
	if err != nil {
		return err
	}
	for _, id := range targetIDs {
		b, n := targetTotal(rows, id)
		if err := st.SaveBackupSizeSample(ctx, store.BackupSizeSample{TargetID: id, Day: now.UTC().Format(forecastDayLayout), Bytes: b, Objects: n}); err != nil {
			return err
		}
	}
	return nil
}

func monthlyCents(bytes int64, centsPerTB int) int64 {
	return int64(math.Round(float64(bytes) / bytesPerTB * float64(centsPerTB)))
}

// growthPerDay is the least squares slope of the samples, and the days they span.
func growthPerDay(samples []store.BackupSizeSample) (slope float64, span int) {
	var xs, ys []float64
	var first time.Time
	for _, s := range samples {
		d, err := time.Parse(forecastDayLayout, s.Day)
		if err != nil {
			continue
		}
		if first.IsZero() {
			first = d
		}
		xs, ys = append(xs, d.Sub(first).Hours()/24), append(ys, float64(s.Bytes))
	}
	if len(xs) < 2 {
		return 0, 0
	}
	var mx, my, num, den float64
	for i := range xs {
		mx, my = mx+xs[i]/float64(len(xs)), my+ys[i]/float64(len(xs))
	}
	for i := range xs {
		num += (xs[i] - mx) * (ys[i] - my)
		den += (xs[i] - mx) * (xs[i] - mx)
	}
	if den == 0 {
		return 0, 0
	}
	return num / den, int(xs[len(xs)-1])
}

// ForecastTarget projects a target's size and price. capacity 0 means unknown.
func ForecastTarget(ctx context.Context, st SizeSampleStore, targetID string, centsPerTB int, capacity int64, now time.Time) (Forecast, error) {
	if err := SampleTargetSizes(ctx, st, []string{targetID}, now); err != nil {
		return Forecast{}, err
	}
	samples, err := st.ListBackupSizeSamples(ctx, targetID, now.Add(-forecastWindow).UTC().Format(forecastDayLayout))
	if err != nil {
		return Forecast{}, err
	}
	out := Forecast{CentsPerTBMonth: centsPerTB, Projections: []ForecastPoint{}, History: samples}
	if n := len(samples); n > 0 {
		out.Bytes, out.Objects = samples[n-1].Bytes, samples[n-1].Objects
	}
	out.MonthlyCents = monthlyCents(out.Bytes, centsPerTB)
	slope, span := growthPerDay(samples)
	out.SampleDays = span
	if span < forecastMinDays {
		return out, nil
	}
	out.BytesPerDay = int64(slope)
	for _, days := range []int{30, 90, 365} {
		b := max(int64(float64(out.Bytes)+slope*float64(days)), 0)
		out.Projections = append(out.Projections, ForecastPoint{Days: days, Bytes: b, MonthlyCents: monthlyCents(b, centsPerTB)})
	}
	if capacity > out.Bytes && slope > 0 {
		d := int(float64(capacity-out.Bytes) / slope)
		out.DaysUntilFull = &d
	}
	return out, nil
}
