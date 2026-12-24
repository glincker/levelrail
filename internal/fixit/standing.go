package fixit

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// StandingLimits bounds what one unattended apply may touch.
type StandingLimits struct {
	MaxTargets int
	MaxBytes   int64
}

// ErrStandingWait means there is nothing to apply right now.
var ErrStandingWait = errors.New("fixit: nothing to apply unattended")

// ErrStandingRefused means the fix is failing but must not run unattended.
var ErrStandingRefused = errors.New("fixit: unattended apply refused")

// StandingEligible reports whether a fix may ever hold a standing approval.
func (f Fix) StandingEligible() bool {
	// ref: 54598e7660ca
	return f.Kind == KindAuto && f.Risk == RiskSafe && !f.NoStanding && f.Run != nil
}

// StandingFixes returns the fixes that may hold a standing approval, sorted by id.
func (e *Engine) StandingFixes() []Fix {
	out := []Fix{}
	for _, f := range e.fixes {
		if f.StandingEligible() {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// standingCheck judges one planned apply. A demoted or hourly capped fix waits.
func standingCheck(v View, lim StandingLimits) error {
	refuse := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrStandingRefused}, args...)...)
	}
	var bytes int64
	for _, c := range v.Changes {
		bytes += c.Bytes
	}
	switch {
	case !v.Failing || v.Kind != KindAuto || v.State != StateOffer:
		return ErrStandingWait
	case v.Risk != RiskSafe:
		return refuse("the fix is no longer marked safe")
	case v.Param != nil:
		return refuse("the fix needs a choice from a person")
	case v.Targets <= 0:
		return refuse("the list of things to change is empty")
	case v.Targets > lim.MaxTargets:
		return refuse("%d targets is over the limit of %d", v.Targets, lim.MaxTargets)
	case bytes > lim.MaxBytes:
		return refuse("%d MiB to remove is over the limit of %d MiB", bytes>>20, lim.MaxBytes>>20)
	}
	return nil
}

// ApplyStanding applies a fix without a click. begin runs after every gate
// passed and before any change, so the caller can persist its intent.
func (e *Engine) ApplyStanding(ctx context.Context, id, actor string, lim StandingLimits, begin func(View) error) (Result, error) {
	f, err := e.get(id)
	if err != nil {
		return Result{}, err
	}
	if !f.StandingEligible() {
		return Result{}, fmt.Errorf("%w: %s cannot hold a standing approval", ErrStandingRefused, id)
	}
	return e.apply(ctx, id, actor, nil, func(v View) error {
		if err := standingCheck(v, lim); err != nil {
			return err
		}
		return begin(v)
	})
}
