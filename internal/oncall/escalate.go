package oncall

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Firing is one alert that is firing now.
type Firing struct {
	RuleID string
	Name   string
	App    string
	Since  time.Time
}

// Notice is one escalation notification to deliver.
type Notice struct {
	Schedule  string
	Step      int
	UserID    string
	ChannelID string
	Alert     Firing
}

// Store loads schedules and remembers which steps were already sent.
type Store interface {
	ListSchedules(ctx context.Context) ([]Schedule, error)
	StepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int) (bool, error)
	MarkStepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int, at time.Time) error
}

// Alerts lists the alerts firing now.
type Alerts interface {
	Firing(ctx context.Context) ([]Firing, error)
}

// Acks reports whether anyone has acknowledged the latest firing of a rule.
type Acks interface {
	Acked(ctx context.Context, ruleID string) (bool, error)
}

// Notifier delivers a notice through the existing notification path.
type Notifier interface {
	Notify(ctx context.Context, n Notice) error
}

// Escalator re-notifies unacknowledged firing alerts as their schedule's steps come due.
type Escalator struct {
	Store    Store
	Alerts   Alerts
	Acks     Acks
	Notifier Notifier
	Now      func() time.Time
}

// Check sends every due, unsent step once. A failed delivery is retried on the next check.
func (e *Escalator) Check(ctx context.Context) error {
	// ref: 7f188e913e5c
	now := e.Now()
	schedules, err := e.Store.ListSchedules(ctx)
	if err != nil {
		return fmt.Errorf("oncall: list schedules: %w", err)
	}
	firing, err := e.Alerts.Firing(ctx)
	if err != nil {
		return fmt.Errorf("oncall: list firing alerts: %w", err)
	}
	var errs []error
	for _, a := range firing {
		acked, err := e.Acks.Acked(ctx, a.RuleID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if acked {
			continue
		}
		for _, s := range schedules {
			if s.Enabled && (s.App == "" || s.App == a.App) {
				errs = append(errs, e.escalate(ctx, s, a, now))
			}
		}
	}
	return errors.Join(errs...)
}

func (e *Escalator) escalate(ctx context.Context, s Schedule, a Firing, now time.Time) error {
	who, err := s.WhoIsOn(now)
	if err != nil {
		return nil // an empty rotation has nobody to page
	}
	// One broken step must not silence the later ones; it stays unmarked and is retried.
	var errs []error
	for i, st := range s.Steps {
		if now.Sub(a.Since) < time.Duration(st.AfterMinutes)*time.Minute {
			break
		}
		sent, err := e.Store.StepSent(ctx, s.ID, a.RuleID, a.Since, i)
		if err != nil {
			errs = append(errs, fmt.Errorf("oncall: schedule %q step %d: %w", s.Name, i+1, err))
			continue
		}
		if sent {
			continue
		}
		n := Notice{Schedule: s.Name, Step: i + 1, UserID: who.UserID, ChannelID: who.ChannelID, Alert: a}
		switch st.Target {
		case TargetNext:
			n.UserID, n.ChannelID = who.Next.UserID, who.Next.ChannelID
		case TargetChannel:
			n.UserID, n.ChannelID = "", st.ChannelID
		}
		if n.ChannelID == "" {
			n.ChannelID = s.DefaultChannelID
		}
		if err := e.Notifier.Notify(ctx, n); err != nil {
			errs = append(errs, fmt.Errorf("oncall: schedule %q step %d: %w", s.Name, i+1, err))
			continue
		}
		if err := e.Store.MarkStepSent(ctx, s.ID, a.RuleID, a.Since, i, now); err != nil {
			errs = append(errs, fmt.Errorf("oncall: schedule %q step %d: %w", s.Name, i+1, err))
		}
	}
	return errors.Join(errs...)
}

// Run checks on an interval read each round so a setting change applies live.
func (e *Escalator) Run(ctx context.Context, interval func(context.Context) time.Duration, onErr func(error)) {
	for {
		d := interval(ctx)
		if d < time.Second {
			d = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
		if err := e.Check(ctx); err != nil && onErr != nil {
			onErr(err)
		}
	}
}
