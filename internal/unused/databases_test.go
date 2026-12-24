package unused

import (
	"testing"
	"time"
)

func TestQuiet(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	from := now.AddDate(0, 0, -7)
	series := func(skip func(time.Time) bool, peaks map[time.Duration]float64) []Sample {
		var out []Sample
		for at := from; !at.After(now); at = at.Add(time.Hour) {
			if skip == nil || !skip(at) {
				out = append(out, Sample{At: at, Width: time.Hour, Peak: peaks[now.Sub(at)]})
			}
		}
		return out
	}
	quiet := series(nil, nil)
	backups := []Span{{From: now.Add(-47*time.Hour - 30*time.Minute), To: now.Add(-47*time.Hour - 29*time.Minute)}, {From: now.Add(-2 * time.Minute), To: now.Add(-time.Minute)}}
	for name, tc := range map[string]struct {
		conns, writes []Sample
		want          string
	}{
		"nothing seen":              {quiet, quiet, ""},
		"no samples":                {nil, nil, UseNotMeasured},
		"writes not measured":       {quiet, nil, UseNotMeasured},
		"measured half the time":    {series(func(at time.Time) bool { return at.Before(now.AddDate(0, 0, -3)) }, nil), quiet, UseNotMeasured},
		"no recent sample":          {quiet[:len(quiet)-3], quiet, UseNotMeasured},
		"client once":               {series(nil, map[time.Duration]float64{100 * time.Hour: 1}), quiet, UseConnections},
		"backup in an hour bucket":  {series(nil, map[time.Duration]float64{48 * time.Hour: 1}), quiet, UseConnections},
		"client beside the backup":  {series(nil, map[time.Duration]float64{48 * time.Hour: 2}), quiet, UseConnections},
		"our own backup":            {append(quiet[:len(quiet)-1:len(quiet)-1], Sample{At: now.Add(-2 * time.Minute), Width: time.Minute, Peak: 1}, Sample{At: now}), quiet, ""},
		"client before the backup":  {append(quiet[:len(quiet)-1:len(quiet)-1], Sample{At: now.Add(-3 * time.Minute), Peak: 1}, Sample{At: now}), quiet, UseConnections},
		"write without connections": {quiet, series(nil, map[time.Duration]float64{5 * time.Hour: 3}), UseWrites},
	} {
		t.Run(name, func(t *testing.T) {
			got := ""
			if uses := Quiet(tc.conns, tc.writes, backups, from, now, 5*time.Minute); len(uses) > 0 {
				got = uses[0].Code
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
