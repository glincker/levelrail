package squeeze

// Reading is one measurement taken before or after a plan is applied.
type Reading struct {
	HostAvailableBytes int64
	// OOMKills is the kernel oom_kill counter, nil when it cannot be read.
	OOMKills *int64
	AppBytes map[string]int64
}

// AppResult compares one candidate; FreedBytes is nil when a reading is missing.
type AppResult struct {
	App           string `json:"app"`
	ExpectedBytes int64  `json:"expected_bytes"`
	FreedBytes    *int64 `json:"freed_bytes"`
}

// Result is the measured effect of a plan. Negative values are reported as read.
type Result struct {
	Apps               []AppResult `json:"apps"`
	ExpectedBytes      int64       `json:"expected_bytes"`
	FreedBytes         int64       `json:"freed_bytes"`
	Unmeasured         int         `json:"unmeasured"`
	HostAvailableDelta int64       `json:"host_available_delta_bytes"`
	OOMKillsDelta      *int64      `json:"oom_kills_delta"`
}

// Measure compares the readings around p's candidates.
func Measure(p Plan, before, after Reading) Result {
	// ref: 5b31129a80b7
	r := Result{ExpectedBytes: p.ExpectedBytes, HostAvailableDelta: after.HostAvailableBytes - before.HostAvailableBytes}
	for _, c := range p.Candidates {
		a := AppResult{App: c.App, ExpectedBytes: c.ExpectedBytes}
		was, ok1 := before.AppBytes[c.App]
		now, ok2 := after.AppBytes[c.App]
		if ok1 && ok2 {
			freed := was - now
			a.FreedBytes = &freed
			r.FreedBytes += freed
		} else {
			r.Unmeasured++
		}
		r.Apps = append(r.Apps, a)
	}
	if before.OOMKills != nil && after.OOMKills != nil {
		d := *after.OOMKills - *before.OOMKills
		r.OOMKillsDelta = &d
	}
	return r
}
