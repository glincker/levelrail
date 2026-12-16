package store

import (
	"context"
	"fmt"
	"sort"
	"time"
)

const (
	sleepWindow7d  = 7 * 24 * time.Hour
	sleepWindow30d = 30 * sleepWindow7d / 7
)

// SleepStats aggregates an app's sleep history. Asleep time counts an open
// sleep interval up to now and clips intervals at the window edges.
type SleepStats struct {
	CurrentlyAsleepSince *time.Time
	AsleepSeconds7d      int64
	AsleepSeconds30d     int64
	WakeCount7d          int
	SleepCount7d         int
	AvgWakeLatencyMs     *int64
	P50WakeLatencyMs     *int64
	P95WakeLatencyMs     *int64
	LastSleptAt          *time.Time
	LastWokeAt           *time.Time
	LastWakeReason       string
	Savings7d            SleepSavings
	Savings30d           SleepSavings
	// LastMemoryBytes and LastCPUPercent are the use measured before the most recent sleep.
	LastMemoryBytes *int64
	LastCPUPercent  *float64
}

// SleepSavings is measured use times real asleep time. Intervals with no
// sample before the sleep count as asleep but never as saved.
type SleepSavings struct {
	AsleepSeconds   int64
	MeasuredSeconds int64
	// MemoryByteSeconds is nil when no asleep interval had a memory sample.
	MemoryByteSeconds *float64
	// CPUPercentSeconds is nil when no asleep interval had a CPU sample.
	CPUPercentSeconds *float64
}

type sleepInterval struct {
	from, to time.Time
	mem      *int64
	cpu      *float64
}

// ComputeSleepStats derives stats at now from events in the last 30 days
// (oldest first). prior is the slept event still open when the window opened, or nil;
// currentSince is app_sleep.Since when the app is asleep now, which covers
// sleeps that predate the history table.
func ComputeSleepStats(events []SleepEvent, prior *SleepEvent, currentSince *time.Time, now time.Time) SleepStats {
	start30 := now.Add(-sleepWindow30d)
	var intervals []sleepInterval
	var open *time.Time
	var st SleepStats
	var mem *int64
	var cpu *float64
	if prior != nil {
		t := start30
		open = &t
		mem, cpu = prior.MemoryBytes, prior.CPUPercent
		st.LastMemoryBytes, st.LastCPUPercent = mem, cpu
	}
	var latencies []int64
	for _, e := range events {
		switch e.Kind {
		case SleepEventSlept:
			if open == nil {
				t := e.At
				open = &t
				mem, cpu = e.MemoryBytes, e.CPUPercent
				st.LastMemoryBytes, st.LastCPUPercent = mem, cpu
			}
			t := e.At
			st.LastSleptAt = &t
			if e.At.After(now.Add(-sleepWindow7d)) {
				st.SleepCount7d++
			}
		case SleepEventWoke:
			if open != nil {
				intervals = append(intervals, sleepInterval{*open, e.At, mem, cpu})
				mem, cpu = nil, nil
				open = nil
			}
			t := e.At
			st.LastWokeAt = &t
			st.LastWakeReason = e.Reason
			if e.At.After(now.Add(-sleepWindow7d)) {
				st.WakeCount7d++
			}
			if e.WakeLatencyMs != nil {
				latencies = append(latencies, *e.WakeLatencyMs)
			}
		}
	}
	if open == nil && currentSince != nil {
		open = currentSince
	}
	if open != nil {
		intervals = append(intervals, sleepInterval{*open, now, mem, cpu})
		t := *open
		st.CurrentlyAsleepSince = &t
	}
	st.Savings7d = sleepSavings(intervals, now.Add(-sleepWindow7d), now)
	st.Savings30d = sleepSavings(intervals, start30, now)
	st.AsleepSeconds7d, st.AsleepSeconds30d = st.Savings7d.AsleepSeconds, st.Savings30d.AsleepSeconds
	if n := len(latencies); n > 0 {
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		var sum int64
		for _, l := range latencies {
			sum += l
		}
		avg := sum / int64(n)
		p95 := latencies[(n*95+99)/100-1]
		p50 := latencies[(n*50+99)/100-1]
		st.AvgWakeLatencyMs, st.P95WakeLatencyMs, st.P50WakeLatencyMs = &avg, &p95, &p50
	}
	return st
}

func sleepSavings(iv []sleepInterval, from, to time.Time) SleepSavings {
	var total, measured time.Duration
	var memSum, cpuSum float64
	var hasMem, hasCPU bool
	for _, i := range iv {
		a, b := i.from, i.to
		if a.Before(from) {
			a = from
		}
		if b.After(to) {
			b = to
		}
		if !b.After(a) {
			continue
		}
		d := b.Sub(a)
		total += d
		if i.mem != nil {
			hasMem = true
			measured += d
			memSum += float64(*i.mem) * d.Seconds()
		}
		if i.cpu != nil {
			hasCPU = true
			cpuSum += *i.cpu * d.Seconds()
		}
	}
	out := SleepSavings{AsleepSeconds: int64(total / time.Second), MeasuredSeconds: int64(measured / time.Second)}
	if hasMem {
		out.MemoryByteSeconds = &memSum
	}
	if hasCPU {
		out.CPUPercentSeconds = &cpuSum
	}
	return out
}

// GetSleepStats loads name's history and aggregates it at now.
func (db *DB) GetSleepStats(ctx context.Context, name string, now time.Time) (SleepStats, error) {
	start := now.Add(-sleepWindow30d)
	events, err := db.ListSleepEventsAsc(ctx, name, start)
	if err != nil {
		return SleepStats{}, err
	}
	prior, err := db.LastSleepStateEventBefore(ctx, name, start)
	if err != nil {
		return SleepStats{}, err
	}
	cur, err := db.GetAppSleep(ctx, name)
	if err != nil {
		return SleepStats{}, fmt.Errorf("store: sleep stats for %q: %w", name, err)
	}
	if prior != nil && prior.Kind != SleepEventSlept {
		prior = nil
	}
	var since *time.Time
	if cur.Sleeping {
		since = &cur.Since
	}
	return ComputeSleepStats(events, prior, since, now), nil
}
