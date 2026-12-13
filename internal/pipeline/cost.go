package pipeline

// ComputeSeconds is the time a run's jobs spent running, summed so that parallel jobs each count.
func ComputeSeconds(jobs []JobSample) int64 {
	// ref: 0554af2e0750
	var n int64
	for _, j := range jobs {
		if j.DurationSeconds > 0 {
			n += j.DurationSeconds
		}
	}
	return n
}

// CostMicros prices compute seconds at a rate in millionths per compute minute, rounded to the nearest micro.
func CostMicros(computeSeconds, ratePerMinuteMicros int64) int64 {
	if computeSeconds <= 0 || ratePerMinuteMicros <= 0 {
		return 0
	}
	return (computeSeconds*ratePerMinuteMicros + 30) / 60
}

// PriceRuns fills the cost fields of the trend and the window total at the given rate.
func (in *Insights) PriceRuns(ratePerMinuteMicros int64) {
	in.RateMicros = ratePerMinuteMicros
	in.CostMicros = 0
	for i := range in.Trend {
		in.Trend[i].CostMicros = CostMicros(in.Trend[i].ComputeSeconds, ratePerMinuteMicros)
		in.CostMicros += in.Trend[i].CostMicros
	}
}
