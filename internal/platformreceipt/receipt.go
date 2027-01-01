// Package platformreceipt adds up what the platform did on its own in a time window, from stored
// records only. A figure with no record behind it is not measured; nothing is estimated.
package platformreceipt

import (
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Status says how far a figure can be trusted.
type Status string

// Statuses.
const (
	Measured Status = "measured"
	// AtLeast means the records do not reach back over the whole window.
	AtLeast     Status = "at_least"
	NotMeasured Status = "not_measured"
)

// Source is one kind of stored record as the caller loaded it.
type Source[T any] struct {
	// Read is false when the records were not loaded; their figures are then not measured.
	Read bool
	// CompleteFrom is the oldest time the rows are complete from, set when older rows were
	// trimmed or cut off by a page limit. Zero means nothing is missing.
	CompleteFrom time.Time
	Rows         []T
}

// Input is everything a receipt is computed from.
type Input struct {
	// From is inclusive, To is exclusive.
	From, To time.Time
	// Sleep rows may start before From, so an interval already open then is counted.
	Sleep Source[store.SleepEvent]
	// Asleep holds what is asleep now. A slept row with no wake counts only when listed here.
	Asleep        []Resource
	Events        Source[store.AppEvent]
	Attempts      Source[store.DeployAttempt]
	Drills        Source[store.BackupDrill]
	Restores      Source[store.RestoreHistory]
	Verifications Source[store.RestoreVerification]
}

// Resource identifies an app or a database.
type Resource struct {
	Kind string
	Name string
}

// Count is a number of things the platform did.
type Count struct {
	Status Status
	N      int
}

// IdleSleep totals the sleeps started by the idle timeout.
type IdleSleep struct {
	Status        Status
	Sleeps        int
	AsleepSeconds int64
	// MeasuredSeconds is the part of AsleepSeconds that had a memory sample.
	MeasuredSeconds int64
	// MemoryByteSeconds is the memory measured at each sleep times the time asleep, nil without a sample.
	MemoryByteSeconds *float64
}

// Wakes covers the wakes a request or a port connection started.
type Wakes struct {
	Status Status
	Wakes  int
	Failed int
	// Timed is how many wakes have a recorded time to healthy; P50Ms and P95Ms are over those only.
	Timed int
	P50Ms *int64
	P95Ms *int64
}

// Receipt is what the platform did between From and To.
type Receipt struct {
	From, To  time.Time
	IdleSleep IdleSleep
	// UnhealthyRestarts are restarts after failed health probes.
	UnhealthyRestarts Count
	// StoppedRestarts are containers started or recreated after they stopped or vanished.
	StoppedRestarts Count
	// AutoRollbacks are automatic rollbacks that finished successfully.
	AutoRollbacks Count
	// RestoreProvenBackups are distinct backups that were restored and passed the check.
	RestoreProvenBackups Count
	Wakes                Wakes
	// RequestsServedOnWake is always not measured: held requests are not recorded.
	RequestsServedOnWake Count
}

// Compute builds the receipt. The same input always gives the same receipt.
func Compute(in Input) Receipt {
	// ref: 2bc1e00eda87
	r := Receipt{From: in.From, To: in.To, RequestsServedOnWake: Count{Status: NotMeasured}}
	r.IdleSleep, r.Wakes = sleepFigures(in)
	r.UnhealthyRestarts = selfHeals(in, "liveness_failed", "startup_failed")
	r.StoppedRestarts = selfHeals(in, "container_stopped", "container_missing")
	r.AutoRollbacks = rollbacks(in)
	r.RestoreProvenBackups = provenBackups(in)
	return r
}

func (in Input) within(t time.Time) bool { return !t.Before(in.From) && t.Before(in.To) }

func status(read bool, completeFrom, from time.Time) Status {
	switch {
	case !read:
		return NotMeasured
	case completeFrom.After(from):
		return AtLeast
	}
	return Measured
}

func count(s Status, n int) Count {
	if s == NotMeasured {
		return Count{Status: s}
	}
	return Count{Status: s, N: n}
}

// selfHeals counts reconciler repairs whose detail starts with one of the reason codes.
func selfHeals(in Input, reasons ...string) Count {
	n := 0
	for _, e := range in.Events.Rows {
		reason, _, _ := strings.Cut(e.Detail, ":")
		if e.Kind == store.AppEventSelfHeal && in.within(e.CreatedAt) && slices.Contains(reasons, reason) {
			n++
		}
	}
	return count(status(in.Events.Read, in.Events.CompleteFrom, in.From), n)
}

func rollbacks(in Input) Count {
	n := 0
	for _, a := range in.Attempts.Rows {
		if a.Source == store.DeployAttemptSourceAutoRollback && a.Status == store.DeployAttemptStatusSucceeded && in.within(a.StartedAt) {
			n++
		}
	}
	return count(status(in.Attempts.Read, in.Attempts.CompleteFrom, in.From), n)
}

// provenBackups reads passed drills and verified restores; with only one of the two loaded it is a lower bound.
func provenBackups(in Input) Count {
	proven := map[string]bool{}
	add := func(backupID, finishedAt string) {
		if at, err := time.Parse(time.RFC3339, finishedAt); err == nil && backupID != "" && in.within(at) {
			proven[backupID] = true
		}
	}
	for _, d := range in.Drills.Rows {
		if d.Status == store.DrillStatusPassed && d.RestoreOK {
			add(d.BackupHistoryID, d.FinishedAt)
		}
	}
	passed := map[string]bool{}
	for _, v := range in.Verifications.Rows {
		if v.Verdict == store.RestoreVerdictPass {
			passed[v.RestoreHistoryID] = true
		}
	}
	for _, h := range in.Restores.Rows {
		if h.Status == store.BackupStatusSucceeded && passed[h.ID] {
			add(h.BackupHistoryID, h.FinishedAt)
		}
	}

	drills := status(in.Drills.Read, in.Drills.CompleteFrom, in.From)
	restores := status(in.Restores.Read && in.Verifications.Read, later(in.Restores.CompleteFrom, in.Verifications.CompleteFrom), in.From)
	switch {
	case drills == NotMeasured && restores == NotMeasured:
		return Count{Status: NotMeasured}
	case drills == Measured && restores == Measured:
		return count(Measured, len(proven))
	}
	return count(AtLeast, len(proven))
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

type openSleep struct {
	at     time.Time
	idle   bool
	memory *int64
}

func sleepFigures(in Input) (IdleSleep, Wakes) {
	st := status(in.Sleep.Read, in.Sleep.CompleteFrom, in.From)
	idle, wakes := IdleSleep{Status: st}, Wakes{Status: st}
	if st == NotMeasured {
		return idle, wakes
	}
	events := slices.Clone(in.Sleep.Rows)
	slices.SortStableFunc(events, func(a, b store.SleepEvent) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return int(a.ID - b.ID)
	})

	var memory float64
	var sampled bool
	closeSleep := func(o openSleep, end time.Time) {
		start, end := later(o.at, in.From), earlier(end, in.To)
		if !o.idle || !end.After(start) {
			return
		}
		d := int64(end.Sub(start) / time.Second)
		idle.Sleeps++
		idle.AsleepSeconds += d
		if o.memory != nil {
			sampled = true
			idle.MeasuredSeconds += d
			memory += float64(*o.memory) * float64(d)
		}
	}

	open := map[Resource]openSleep{}
	var latencies []int64
	for _, e := range events {
		key := Resource{Kind: e.ResourceKind, Name: e.ServiceName}
		if key.Kind == "" {
			key.Kind = store.SleepResourceApp
		}
		byRequest := e.Reason == store.SleepReasonRequest || e.Reason == store.SleepReasonPort
		switch e.Kind {
		case store.SleepEventSlept:
			if _, ok := open[key]; !ok {
				open[key] = openSleep{at: e.At, idle: e.Reason == store.SleepReasonIdleTimeout, memory: e.MemoryBytes}
			}
		case store.SleepEventWoke, store.SleepEventDisabled:
			if o, ok := open[key]; ok {
				closeSleep(o, e.At)
				delete(open, key)
			}
			if e.Kind == store.SleepEventWoke && byRequest && in.within(e.At) {
				wakes.Wakes++
				if e.WakeLatencyMs != nil {
					latencies = append(latencies, *e.WakeLatencyMs)
				}
			}
		case store.SleepEventWakeFailed:
			if byRequest && in.within(e.At) {
				wakes.Failed++
			}
		}
	}
	// Walk Asleep, not the map, so float addition happens in a fixed order.
	still := slices.Clone(in.Asleep)
	slices.SortFunc(still, func(a, b Resource) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, key := range still {
		if o, ok := open[key]; ok {
			closeSleep(o, in.To)
			delete(open, key)
		}
	}

	if sampled {
		idle.MemoryByteSeconds = &memory
	}
	if n := len(latencies); n > 0 {
		slices.Sort(latencies)
		p50, p95 := latencies[(n*50+99)/100-1], latencies[(n*95+99)/100-1]
		wakes.Timed, wakes.P50Ms, wakes.P95Ms = n, &p50, &p95
	}
	return idle, wakes
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
