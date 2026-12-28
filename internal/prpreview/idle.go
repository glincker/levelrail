// Package prpreview holds pure logic for pull request previews.
package prpreview

// IdleService is one preview service's sleep state.
type IdleService struct {
	Sleeping    bool
	IdleMinutes int
	// MemoryBytes is what the service held when it last went to sleep, nil when never measured.
	MemoryBytes *float64
	// GiBHours7d is memory saved over the last 7 days, nil when unknown.
	GiBHours7d *float64
}

// Idle is one preview's sleep summary.
type Idle struct {
	Asleep      bool `json:"asleep"`
	IdleMinutes int  `json:"idle_minutes"`
	// FreedBytes is memory not held right now because the preview is asleep.
	FreedBytes int64    `json:"freed_bytes"`
	GiBHours7d *float64 `json:"memory_gib_hours_7d"`
}

// SummarizeIdle folds a preview's services. Asleep means every service sleeps.
func SummarizeIdle(services []IdleService) Idle {
	// ref: 1f0f27436eac
	out := Idle{Asleep: len(services) > 0}
	for _, s := range services {
		out.IdleMinutes = max(out.IdleMinutes, s.IdleMinutes)
		if !s.Sleeping {
			out.Asleep = false
		} else if s.MemoryBytes != nil {
			out.FreedBytes += int64(*s.MemoryBytes)
		}
		if s.GiBHours7d != nil {
			if out.GiBHours7d == nil {
				out.GiBHours7d = new(float64)
			}
			*out.GiBHours7d += *s.GiBHours7d
		}
	}
	return out
}
