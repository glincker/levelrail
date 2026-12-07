// Package gameday runs one timed recovery rehearsal over the existing DR pieces and
// reports the measured recovery point and time against the configured targets.
package gameday

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Step and report states.
const (
	StatusPass    = "pass"
	StatusFail    = "fail"
	StatusSkipped = "skipped"

	StatePassed = "passed"
	StateFailed = "failed"
)

// ErrBusy means a game day is already running.
var ErrBusy = errors.New("a game day is already running")

// Step is one timed piece of the rehearsal.
type Step struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	// EstimateSeconds is time a real recovery would still need that the rehearsal does not spend.
	EstimateSeconds int64 `json:"estimate_seconds,omitempty"`
}

// Report is the stored outcome of one run.
type Report struct {
	ID         string    `json:"id"`
	State      string    `json:"state"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Steps      []Step    `json:"steps"`
	Failures   int       `json:"failures"`
	TotalMS    int64     `json:"total_ms"`
	// MeasuredRTOSeconds is the elapsed rehearsal time plus the steps' estimates.
	MeasuredRTOSeconds int64 `json:"measured_rto_seconds"`
	// MeasuredRPOSeconds is the oldest backup a recovery would use, nil when no step could tell.
	MeasuredRPOSeconds *int64 `json:"measured_rpo_seconds,omitempty"`
	TargetRPOSeconds   int64  `json:"target_rpo_seconds,omitempty"`
	TargetRTOSeconds   int64  `json:"target_rto_seconds,omitempty"`
	// RPOMet and RTOMet are nil when no target is set or nothing was measured.
	RPOMet *bool `json:"rpo_met,omitempty"`
	RTOMet *bool `json:"rto_met,omitempty"`
}

// Outcome is what a step reports on success.
type Outcome struct {
	Detail          string
	EstimateSeconds int64
	// DataAgeSeconds is the age of the backup the step would restore from.
	DataAgeSeconds *int64
	Skip           bool
}

// NamedStep is one runnable step. An error marks it failed; the run goes on.
type NamedStep struct {
	Name string
	Run  func(ctx context.Context) (Outcome, error)
}

// Targets are the recovery objectives; zero means unset.
type Targets struct {
	RPOHours   int
	RTOMinutes int
}

// ErrNotFound is returned by a RunStore before the first run.
var ErrNotFound = errors.New("gameday: no run yet")

// Row is one persisted report; Report is its JSON.
type Row struct {
	ID         string
	State      string
	StartedAt  string
	FinishedAt string
	Report     string
}

// RunStore persists the latest report. Keeping it free of the store package keeps this package's dependents small.
type RunStore interface {
	SaveRun(ctx context.Context, r Row) error
	LatestRun(ctx context.Context) (Row, error)
}

// Runner executes steps in order and stores the report. One run at a time.
type Runner struct {
	Steps   []NamedStep
	Targets Targets
	Store   RunStore
	Now     func() time.Time

	mu sync.Mutex
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run executes every step, times it and saves the report.
func (r *Runner) Run(ctx context.Context) (Report, error) {
	if !r.mu.TryLock() {
		return Report{}, ErrBusy
	}
	defer r.mu.Unlock()
	id, err := newID()
	if err != nil {
		return Report{}, err
	}
	rep := Report{ID: id, StartedAt: r.now().UTC(), Steps: make([]Step, 0, len(r.Steps))}
	var estimates int64
	for _, s := range r.Steps {
		start := r.now()
		out, err := s.Run(ctx)
		step := Step{Name: s.Name, DurationMS: r.now().Sub(start).Milliseconds(), Detail: out.Detail, EstimateSeconds: out.EstimateSeconds}
		switch {
		case err != nil:
			step.Status = StatusFail
			step.Detail = err.Error()
			rep.Failures++
		case out.Skip:
			step.Status = StatusSkipped
		default:
			step.Status = StatusPass
			estimates += out.EstimateSeconds
			if out.DataAgeSeconds != nil && (rep.MeasuredRPOSeconds == nil || *out.DataAgeSeconds > *rep.MeasuredRPOSeconds) {
				v := *out.DataAgeSeconds
				rep.MeasuredRPOSeconds = &v
			}
		}
		rep.Steps = append(rep.Steps, step)
	}
	rep.FinishedAt = r.now().UTC()
	rep.TotalMS = rep.FinishedAt.Sub(rep.StartedAt).Milliseconds()
	rep.MeasuredRTOSeconds = rep.TotalMS/1000 + estimates
	rep.State = StatePassed
	if rep.Failures > 0 {
		rep.State = StateFailed
	}
	r.judge(&rep)
	if r.Store != nil {
		if err := r.save(ctx, rep); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// judge compares the measurements with the targets. A failed step means recovery was not shown to work, so RTO is not met.
func (r *Runner) judge(rep *Report) {
	if r.Targets.RPOHours > 0 {
		rep.TargetRPOSeconds = int64(r.Targets.RPOHours) * 3600
		if rep.MeasuredRPOSeconds != nil {
			met := *rep.MeasuredRPOSeconds <= rep.TargetRPOSeconds
			rep.RPOMet = &met
		}
	}
	if r.Targets.RTOMinutes > 0 {
		rep.TargetRTOSeconds = int64(r.Targets.RTOMinutes) * 60
		met := rep.Failures == 0 && rep.MeasuredRTOSeconds <= rep.TargetRTOSeconds
		rep.RTOMet = &met
	}
}

func (r *Runner) save(ctx context.Context, rep Report) error {
	body, err := json.Marshal(rep)
	if err != nil {
		return fmt.Errorf("gameday: encode report: %w", err)
	}
	row := Row{ID: rep.ID, State: rep.State, StartedAt: rep.StartedAt.Format(time.RFC3339Nano), FinishedAt: rep.FinishedAt.Format(time.RFC3339Nano), Report: string(body)}
	return r.Store.SaveRun(context.WithoutCancel(ctx), row)
}

// Latest returns the newest stored report; found is false before the first run.
func Latest(ctx context.Context, s RunStore) (Report, bool, error) {
	row, err := s.LatestRun(ctx)
	if errors.Is(err, ErrNotFound) {
		return Report{}, false, nil
	}
	if err != nil {
		return Report{}, false, err
	}
	var rep Report
	if err := json.Unmarshal([]byte(row.Report), &rep); err != nil {
		return Report{}, false, fmt.Errorf("gameday: decode report: %w", err)
	}
	return rep, true, nil
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gameday: id: %w", err)
	}
	return "gd-" + hex.EncodeToString(b), nil
}
