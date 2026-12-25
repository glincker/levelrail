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
	// StateRunning marks a run that has started and not stored its result yet.
	StateRunning = "running"
	// StateInterrupted is a running row nobody is working on any more: the control plane stopped mid-run.
	StateInterrupted = "interrupted"
)

// Reason codes say why a step failed, was skipped or checked only in part. Clients pick the next action from them.
const (
	ReasonNotConfigured    = "not_configured"
	ReasonNoBackup         = "no_backup"
	ReasonBackupDamaged    = "backup_damaged"
	ReasonNewerSchema      = "newer_schema"
	ReasonKeyMissing       = "drill_key_missing"
	ReasonKeyWrong         = "drill_key_wrong"
	ReasonResourcesBlocked = "resources_blocked"
	ReasonBusy             = "busy"
	ReasonTimedOut         = "timed_out"
	ReasonUnsupported      = "unsupported"
	ReasonCouldNotRun      = "could_not_run"
)

// StepError is a step failure with a stable reason and a message that is safe to store and show.
type StepError struct {
	Reason  string
	Message string
}

func (e *StepError) Error() string { return e.Message }

// ErrBusy means a game day is already running.
var ErrBusy = errors.New("a game day is already running")

// Step is one timed piece of the rehearsal.
type Step struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	// Reason is empty on a plain pass and on reports stored before reasons existed.
	Reason     string `json:"reason,omitempty"`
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
	// CurrentStep names the step in progress, or the one an interrupted run stopped in.
	CurrentStep string `json:"current_step,omitempty"`
	Failures    int    `json:"failures"`
	TotalMS     int64  `json:"total_ms"`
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
	Reason          string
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

// HistoryStore lists stored runs of any state, newest first.
type HistoryStore interface {
	ListRuns(ctx context.Context, limit int) ([]Row, error)
}

// RunStore persists reports; LatestRun returns the newest one that finished. Keeping it free of the store package keeps this package's dependents small.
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

	mu    sync.Mutex
	begun *Report
}

// Begin stores the run as running before any step starts and returns its ID, so a restart mid-run stays visible.
func (r *Runner) Begin(ctx context.Context) (string, error) {
	if !r.mu.TryLock() {
		return "", ErrBusy
	}
	defer r.mu.Unlock()
	id, err := newID()
	if err != nil {
		return "", err
	}
	rep := Report{ID: id, State: StateRunning, StartedAt: r.now().UTC(), Steps: make([]Step, 0, len(r.Steps))}
	if err := r.save(ctx, rep); err != nil {
		return "", err
	}
	r.begun = &rep
	return id, nil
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
	tracked := r.begun != nil
	var rep Report
	if tracked {
		rep, r.begun = *r.begun, nil
	} else {
		id, err := newID()
		if err != nil {
			return Report{}, err
		}
		rep = Report{ID: id, StartedAt: r.now().UTC(), Steps: make([]Step, 0, len(r.Steps))}
	}
	var estimates int64
	for _, s := range r.Steps {
		if tracked {
			rep.CurrentStep = s.Name
			// Progress only: a missed write must not stop the rehearsal, the final save reports its own error.
			_ = r.save(ctx, rep)
		}
		start := r.now()
		out, err := s.Run(ctx)
		step := Step{Name: s.Name, DurationMS: r.now().Sub(start).Milliseconds(), Detail: out.Detail, Reason: out.Reason, EstimateSeconds: out.EstimateSeconds}
		switch {
		case err != nil:
			step.Status = StatusFail
			step.Detail = err.Error()
			var se *StepError
			if errors.As(err, &se) {
				step.Reason = se.Reason
			}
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
	rep.CurrentStep = ""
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
	row := Row{ID: rep.ID, State: rep.State, StartedAt: rep.StartedAt.Format(time.RFC3339Nano), Report: string(body)}
	if !rep.FinishedAt.IsZero() {
		row.FinishedAt = rep.FinishedAt.Format(time.RFC3339Nano)
	}
	return r.Store.SaveRun(context.WithoutCancel(ctx), row)
}

// History returns up to limit stored reports of any state, newest first. A row that cannot be decoded is left out.
func History(ctx context.Context, s HistoryStore, limit int) ([]Report, error) {
	rows, err := s.ListRuns(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Report, 0, len(rows))
	for _, row := range rows {
		var rep Report
		if err := json.Unmarshal([]byte(row.Report), &rep); err != nil {
			continue
		}
		out = append(out, rep)
	}
	return out, nil
}

// Latest returns the newest finished report; found is false before the first run.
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
