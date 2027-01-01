package upgraderehearsal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// CopyPrefix starts the name of every throwaway copy, so leftovers can be found.
const CopyPrefix = "rehearsal-"

const defaultCleanupTimeout = 5 * time.Minute

// Copy identifies the throwaway database. It deliberately carries no handle on the source.
type Copy struct {
	Name, Engine, Version string
}

// Sandbox acts on throwaway copies only.
type Sandbox interface {
	// Create starts an empty, isolated database on c.Version.
	Create(ctx context.Context, c Copy) error
	// Restore loads the backup into the copy.
	Restore(ctx context.Context, c Copy, backup store.BackupHistory) error
	// Upgrade dumps the copy and reloads it on the new version.
	Upgrade(ctx context.Context, c Copy, toVersion string) error
	// Verify checks the upgraded copy serves the version and the data.
	Verify(ctx context.Context, c Copy, toVersion string) error
	// Destroy removes the copy and its volumes. It must succeed when nothing exists.
	Destroy(ctx context.Context, c Copy) error
}

// Status is the outcome of a rehearsal.
type Status string

// The possible outcomes.
const (
	StatusPassed  Status = "passed"
	StatusFailed  Status = "failed"
	StatusRefused Status = "refused"
)

// Result is the record of one rehearsal. Durations are measured, not estimated.
type Result struct {
	Database    string    `json:"database"`
	Engine      string    `json:"engine"`
	FromVersion string    `json:"from_version"`
	ToVersion   string    `json:"to_version"`
	Status      Status    `json:"status"`
	BackupID    string    `json:"backup_id,omitempty"`
	Refusals    []Refusal `json:"refusals,omitempty"`
	// CopyName is set once a copy was attempted.
	CopyName        string        `json:"copy_name,omitempty"`
	FailedStep      Step          `json:"failed_step,omitempty"`
	Error           string        `json:"error,omitempty"`
	RestoreDuration time.Duration `json:"restore_duration_ns,omitempty"`
	UpgradeDuration time.Duration `json:"upgrade_duration_ns,omitempty"`
	TotalDuration   time.Duration `json:"total_duration_ns,omitempty"`
	// CleanupError means the copy named by CopyName may still exist.
	CleanupError string    `json:"cleanup_error,omitempty"`
	StartedAt    time.Time `json:"started_at"`
}

// Runner executes plans.
type Runner struct {
	Sandbox        Sandbox
	Now            func() time.Time
	CleanupTimeout time.Duration
}

func (r *Runner) now() time.Time {
	// ref: 164770f52070
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run rehearses the plan. A refused or failed rehearsal is reported in the Result;
// the error is only for a runner that cannot run at all.
func (r *Runner) Run(ctx context.Context, p Plan) (res Result, err error) {
	res = Result{
		Database: p.Source.Name, Engine: p.Source.Engine, FromVersion: p.Source.Version, ToVersion: p.ToVersion,
		BackupID: p.BackupID, StartedAt: r.now(),
	}
	if !p.Allowed() {
		res.Status, res.Refusals = StatusRefused, p.Refusals
		return res, nil
	}
	if r.Sandbox == nil {
		return res, errors.New("upgrade rehearsal: no sandbox configured")
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return res, fmt.Errorf("upgrade rehearsal: name the copy: %w", err)
	}
	c := Copy{Name: CopyPrefix + hex.EncodeToString(suffix), Engine: p.Source.Engine, Version: p.Source.Version}
	res.CopyName = c.Name

	// Deferred so a failed create, a cancelled context or a panic still removes the copy.
	defer func() {
		timeout := r.CleanupTimeout
		if timeout <= 0 {
			timeout = defaultCleanupTimeout
		}
		cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := r.Sandbox.Destroy(cleanCtx, c); err != nil {
			res.CleanupError = err.Error()
		}
		res.TotalDuration = r.now().Sub(res.StartedAt)
	}()

	step := func(s Step, took *time.Duration, fn func() error) bool {
		start := r.now()
		err := ctx.Err()
		if err == nil {
			err = fn()
		}
		if took != nil {
			*took = r.now().Sub(start)
		}
		if err != nil {
			res.Status, res.FailedStep, res.Error = StatusFailed, s, err.Error()
		}
		return err == nil
	}

	if step(StepCreate, nil, func() error { return r.Sandbox.Create(ctx, c) }) &&
		step(StepRestore, &res.RestoreDuration, func() error { return r.Sandbox.Restore(ctx, c, p.backup) }) &&
		step(StepUpgrade, &res.UpgradeDuration, func() error { return r.Sandbox.Upgrade(ctx, c, p.ToVersion) }) &&
		step(StepVerify, nil, func() error { return r.Sandbox.Verify(ctx, c, p.ToVersion) }) {
		res.Status = StatusPassed
	}
	return res, nil
}
