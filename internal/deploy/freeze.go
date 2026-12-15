package deploy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// MaxFreezeDuration bounds one freeze window so a typo cannot freeze an
// app for months.
const MaxFreezeDuration = 31 * 24 * time.Hour

// ErrFrozen marks a deploy refused because a freeze window is active.
var ErrFrozen = errors.New("deploy frozen")

// FreezeStore lists freeze windows by scope. *store.DB satisfies this.
type FreezeStore interface {
	ListDeployFreezeWindows(ctx context.Context, scopes ...string) ([]store.DeployFreezeWindow, error)
}

// FreezeStatus is whether automatic deploys to a service are held now.
type FreezeStatus struct {
	Frozen bool
	// Until is when the latest-ending active window closes.
	Until    time.Time
	Reason   string
	WindowID string
	// Locked marks the emergency lock: no override, and it has no end time.
	Locked bool
	// Named marks an active named freeze, which only a root caller may override.
	Named      bool
	WindowName string
}

// ActiveText names how long the freeze lasts: an end time, or the lock that has none.
func (s FreezeStatus) ActiveText() string {
	if s.Locked {
		return "by the emergency lock"
	}
	return "until " + s.Until.UTC().Format(time.RFC3339)
}

// FrozenError is ErrFrozen with the window that caused it.
type FrozenError struct{ Status FreezeStatus }

func (e *FrozenError) Error() string {
	if e.Status.Locked {
		return "deploys are locked by an emergency lock (" + e.Status.Reason + ")"
	}
	msg := "deploy frozen until " + e.Status.Until.UTC().Format(time.RFC3339)
	if e.Status.Reason != "" {
		msg += " (" + e.Status.Reason + ")"
	}
	return msg
}

// Is lets errors.Is(err, ErrFrozen) match.
func (e *FrozenError) Is(target error) bool { return target == ErrFrozen }

// ValidateFreezeWindow checks a window before it is stored.
func ValidateFreezeWindow(w store.DeployFreezeWindow) error {
	loc := time.UTC
	if w.Timezone != "" {
		var err error
		if loc, err = time.LoadLocation(w.Timezone); err != nil {
			return fmt.Errorf("timezone: %w", err)
		}
	}
	if err := cronexpr.Validate(w.Cron, loc, time.Now()); err != nil {
		return fmt.Errorf("cron: %w", err)
	}
	if w.Duration < time.Minute || w.Duration > MaxFreezeDuration {
		return fmt.Errorf("duration must be between 1m and %s", MaxFreezeDuration)
	}
	return nil
}

// WindowActive reports whether w covers now and, if so, when it ends. The
// cron expression is evaluated on the wall clock of w.Timezone.
func WindowActive(w store.DeployFreezeWindow, now time.Time) (bool, time.Time, error) {
	if w.Scope == store.DeployFreezeScopeVacation {
		return vacationActive(w, now)
	}
	sched, err := cronexpr.Parse(w.Cron)
	if err != nil {
		return false, time.Time{}, fmt.Errorf("freeze window %s: %w", w.ID, err)
	}
	loc := time.UTC
	if w.Timezone != "" {
		if loc, err = time.LoadLocation(w.Timezone); err != nil {
			return false, time.Time{}, fmt.Errorf("freeze window %s: timezone: %w", w.ID, err)
		}
	}
	// cronexpr works in UTC; shift the wall clock of loc into UTC fields.
	local := now.In(loc)
	wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
	start := sched.Next(wall.Add(-w.Duration))
	if start.IsZero() || start.After(wall) {
		return false, time.Time{}, nil
	}
	// Frequent crons overlap: the window ends from the latest start not after now.
	for next := sched.Next(start); !next.IsZero() && !next.After(wall); next = sched.Next(start) {
		start = next
	}
	endWall := start.Add(w.Duration)
	end := time.Date(endWall.Year(), endWall.Month(), endWall.Day(), endWall.Hour(), endWall.Minute(), endWall.Second(), 0, loc)
	return true, end, nil
}

// ActiveFreeze folds windows into one status at now. A window that fails to
// evaluate is treated as active: a broken freeze must fail closed.
func ActiveFreeze(windows []store.DeployFreezeWindow, now time.Time) FreezeStatus {
	var st FreezeStatus
	for _, w := range windows {
		active, end, err := WindowActive(w, now)
		if err != nil {
			active, end = true, now.Add(time.Minute)
		}
		if !active {
			continue
		}
		st.Frozen = true
		if end.After(st.Until) {
			st.Until, st.Reason, st.WindowID = end, w.Reason, w.ID
		}
	}
	return st
}

// CheckFreeze returns serviceName's freeze status from its own and the
// global windows.
func CheckFreeze(ctx context.Context, fs FreezeStore, serviceName string, now time.Time) (FreezeStatus, error) {
	if fs == nil {
		return FreezeStatus{}, nil
	}
	if ls, ok := fs.(EmergencyLockReader); ok {
		lock, err := ls.EmergencyLockState(ctx)
		if err != nil {
			return FreezeStatus{}, fmt.Errorf("deploy: check emergency lock for %q: %w", serviceName, err)
		}
		if lock.Locked {
			return FreezeStatus{Frozen: true, Locked: true, Reason: lock.Reason, WindowID: "emergency-lock"}, nil
		}
	}
	windows, err := fs.ListDeployFreezeWindows(ctx, store.DeployFreezeScopeApp(serviceName), store.DeployFreezeScopeGlobal, store.DeployFreezeScopeVacation)
	if err != nil {
		return FreezeStatus{}, fmt.Errorf("deploy: check freeze for %q: %w", serviceName, err)
	}
	if mf, ok := fs.(MaintenanceFreezeStore); ok {
		extra, err := mf.FreezeMaintenanceWindows(ctx, serviceName, now)
		if err != nil {
			return FreezeStatus{}, fmt.Errorf("deploy: check maintenance freeze for %q: %w", serviceName, err)
		}
		windows = append(windows, extra...)
	}
	st := ActiveFreeze(windows, now)
	if nf, ok := fs.(NamedFreezeStore); ok {
		var err error
		if st, err = foldNamedFreeze(ctx, nf, serviceName, now, st); err != nil {
			return FreezeStatus{}, fmt.Errorf("deploy: check named freeze for %q: %w", serviceName, err)
		}
	}
	return st, nil
}

// EmergencyLockReader is the optional source of the instance-wide emergency lock; *store.DB satisfies it.
type EmergencyLockReader interface {
	EmergencyLockState(ctx context.Context) (store.EmergencyLock, error)
}

// MaintenanceFreezeStore is the optional source of freeze-enabled
// maintenance windows; *store.DB satisfies it.
type MaintenanceFreezeStore interface {
	FreezeMaintenanceWindows(ctx context.Context, serviceName string, now time.Time) ([]store.DeployFreezeWindow, error)
}

// VacationWindow is the one-off freeze that starts at start and lasts days.
func VacationWindow(start time.Time, days int, reason string) store.DeployFreezeWindow {
	return store.DeployFreezeWindow{
		Scope: store.DeployFreezeScopeVacation, Cron: start.UTC().Format(time.RFC3339),
		Duration: time.Duration(days) * 24 * time.Hour, Timezone: "UTC", Reason: reason,
	}
}

// ValidateVacationDays bounds a vacation by the same cap as any freeze window.
func ValidateVacationDays(days int) error {
	if days < 1 || time.Duration(days)*24*time.Hour > MaxFreezeDuration {
		return fmt.Errorf("days must be between 1 and %d", int(MaxFreezeDuration/(24*time.Hour)))
	}
	return nil
}

func vacationActive(w store.DeployFreezeWindow, now time.Time) (bool, time.Time, error) {
	start, err := time.Parse(time.RFC3339, w.Cron)
	if err != nil {
		return false, time.Time{}, fmt.Errorf("vacation freeze %s: start: %w", w.ID, err)
	}
	end := start.Add(w.Duration)
	if now.Before(start) || !now.Before(end) {
		return false, time.Time{}, nil
	}
	return true, end, nil
}
