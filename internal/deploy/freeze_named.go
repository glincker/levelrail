package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// FreezeTarget is the app a deploy touches and the environment it sits in.
type FreezeTarget struct {
	App     string
	EnvID   string
	EnvName string
}

// NamedFreezeStore is the optional source of named freezes; *store.DB satisfies it.
type NamedFreezeStore interface {
	ListDeployFreezes(ctx context.Context) ([]store.DeployFreeze, error)
	AppEnvironment(ctx context.Context, app string) (id, name string, err error)
}

// ValidateNamedFreeze checks a named freeze before it is stored.
func ValidateNamedFreeze(f store.DeployFreeze) error {
	// ref: 6644ad0dfa74
	if strings.TrimSpace(f.Name) == "" {
		return errors.New("name is required")
	}
	if _, err := time.LoadLocation(f.Timezone); err != nil || f.Timezone == "" {
		return fmt.Errorf("timezone %q is not an IANA zone", f.Timezone)
	}
	switch f.Kind {
	case store.FreezeKindOnce:
		if f.StartsAt.IsZero() || !f.EndsAt.After(f.StartsAt) {
			return errors.New("a one-off freeze needs starts_at and a later ends_at")
		}
		if f.EndsAt.Sub(f.StartsAt) > MaxFreezeDuration {
			return fmt.Errorf("a freeze lasts at most %s", MaxFreezeDuration)
		}
	case store.FreezeKindWeekly:
		if _, _, ok := parseClock(f.StartTime); !ok {
			return errors.New("start_time must look like 22:00")
		}
		d := time.Duration(f.DurationMinutes) * time.Minute
		if d < time.Minute || d > MaxFreezeDuration {
			return fmt.Errorf("duration_minutes must be between 1 and %d", int(MaxFreezeDuration/time.Minute))
		}
		if len(f.Weekdays) == 0 {
			return errors.New("a weekly freeze needs at least one weekday, 0 is Sunday")
		}
		for _, d := range f.Weekdays {
			if d < 0 || d > 6 {
				return errors.New("weekdays are 0 (Sunday) to 6 (Saturday)")
			}
		}
	default:
		return errors.New("kind must be once or weekly")
	}
	switch f.Scope {
	case store.FreezeScopeAll:
	case store.FreezeScopeEnv:
		if strings.TrimSpace(f.Environment) == "" {
			return errors.New("an environment freeze needs environment")
		}
	case store.FreezeScopeApps:
		if len(f.Apps) == 0 {
			return errors.New("an apps freeze needs at least one app")
		}
	default:
		return errors.New("scope must be all, environment or apps")
	}
	return nil
}

func parseClock(s string) (h, m int, ok bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

// FreezeApplies reports whether a freeze's scope covers the target.
func FreezeApplies(f store.DeployFreeze, t FreezeTarget) bool {
	switch f.Scope {
	case store.FreezeScopeAll:
		return true
	case store.FreezeScopeEnv:
		return t.EnvID != "" && f.Environment == t.EnvID || t.EnvName != "" && strings.EqualFold(f.Environment, t.EnvName)
	case store.FreezeScopeApps:
		return slices.Contains(f.Apps, t.App)
	}
	return false
}

// FreezeActiveAt reports whether f covers now and, if so, when that window ends. A weekly window
// that starts late in the evening keeps covering the hours after midnight.
func FreezeActiveAt(f store.DeployFreeze, now time.Time) (bool, time.Time) {
	if !f.Enabled {
		return false, time.Time{}
	}
	if f.Kind == store.FreezeKindOnce {
		if now.Before(f.StartsAt) || !now.Before(f.EndsAt) {
			return false, time.Time{}
		}
		return true, f.EndsAt
	}
	loc, err := time.LoadLocation(f.Timezone)
	h, m, ok := parseClock(f.StartTime)
	if err != nil || !ok {
		// A freeze that cannot be evaluated fails closed.
		return true, now.Add(time.Minute)
	}
	dur := time.Duration(f.DurationMinutes) * time.Minute
	local := now.In(loc)
	back := int(dur/(24*time.Hour)) + 1
	for d := 0; d <= back; d++ {
		day := local.AddDate(0, 0, -d)
		if !slices.Contains(f.Weekdays, int(day.Weekday())) {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
		if !now.Before(start) && now.Before(start.Add(dur)) {
			return true, start.Add(dur)
		}
	}
	return false, time.Time{}
}

// ActiveNamedFreeze returns the active freeze that covers the target and ends last.
func ActiveNamedFreeze(list []store.DeployFreeze, t FreezeTarget, now time.Time) (store.DeployFreeze, time.Time, bool) {
	var best store.DeployFreeze
	var until time.Time
	found := false
	for _, f := range list {
		if !FreezeApplies(f, t) {
			continue
		}
		if active, end := FreezeActiveAt(f, now); active && (!found || end.After(until)) {
			best, until, found = f, end, true
		}
	}
	return best, until, found
}

// foldNamedFreeze adds the active named freeze, if any, to a status built from the older windows.
func foldNamedFreeze(ctx context.Context, nf NamedFreezeStore, app string, now time.Time, st FreezeStatus) (FreezeStatus, error) {
	list, err := nf.ListDeployFreezes(ctx)
	if err != nil || len(list) == 0 {
		return st, err
	}
	t := FreezeTarget{App: app}
	if slices.ContainsFunc(list, func(f store.DeployFreeze) bool { return f.Enabled && f.Scope == store.FreezeScopeEnv }) {
		if t.EnvID, t.EnvName, err = nf.AppEnvironment(ctx, app); err != nil {
			return st, err
		}
	}
	return withNamedFreeze(st, list, t, now), nil
}

// withNamedFreeze folds the active freeze of list that covers t into st.
func withNamedFreeze(st FreezeStatus, list []store.DeployFreeze, t FreezeTarget, now time.Time) FreezeStatus {
	f, until, ok := ActiveNamedFreeze(list, t, now)
	if !ok {
		return st
	}
	st.Named = true
	if !st.Frozen || until.After(st.Until) {
		reason := fmt.Sprintf("window %q", f.Name)
		if f.Reason != "" {
			reason += ": " + f.Reason
		}
		st.Until, st.Reason, st.WindowID, st.WindowName = until, reason, f.ID, f.Name
	}
	st.Frozen = true
	return st
}
