package oncall

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// FromStore converts a stored schedule; the store keeps its own types so it stays free of this package.
func FromStore(s store.OnCallSchedule) Schedule {
	// ref: f49612af5f57
	out := Schedule{ID: s.ID, Name: s.Name, Timezone: s.Timezone, Handoff: s.Handoff, HandoffWeekday: s.HandoffWeekday,
		HandoffTime: s.HandoffTime, StartDate: s.StartDate, App: s.App, DefaultChannelID: s.DefaultChannelID,
		Enabled: s.Enabled, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
	for _, m := range s.Members {
		out.Members = append(out.Members, Member(m))
	}
	for _, o := range s.Overrides {
		out.Overrides = append(out.Overrides, Override(o))
	}
	for _, st := range s.Steps {
		out.Steps = append(out.Steps, Step(st))
	}
	return out
}

// ToStore converts a schedule for saving.
func ToStore(s Schedule) store.OnCallSchedule {
	out := store.OnCallSchedule{ID: s.ID, Name: s.Name, Timezone: s.Timezone, Handoff: s.Handoff, HandoffWeekday: s.HandoffWeekday,
		HandoffTime: s.HandoffTime, StartDate: s.StartDate, App: s.App, DefaultChannelID: s.DefaultChannelID,
		Enabled: s.Enabled, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
		Members: []store.OnCallMember{}, Overrides: []store.OnCallOverride{}, Steps: []store.OnCallStep{}}
	for _, m := range s.Members {
		out.Members = append(out.Members, store.OnCallMember(m))
	}
	for _, st := range s.Steps {
		out.Steps = append(out.Steps, store.OnCallStep(st))
	}
	return out
}

// StoreAdapter lets the escalator read schedules and escalation marks from the store.
type StoreAdapter struct{ DB *store.DB }

// ListSchedules satisfies Store.
func (a StoreAdapter) ListSchedules(ctx context.Context) ([]Schedule, error) {
	list, err := a.DB.ListOnCallSchedules(ctx)
	out := make([]Schedule, 0, len(list))
	for _, s := range list {
		out = append(out, FromStore(s))
	}
	return out, err
}

// StepSent satisfies Store.
func (a StoreAdapter) StepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int) (bool, error) {
	return a.DB.StepSent(ctx, scheduleID, ruleID, since, step)
}

// MarkStepSent satisfies Store.
func (a StoreAdapter) MarkStepSent(ctx context.Context, scheduleID, ruleID string, since time.Time, step int, at time.Time) error {
	return a.DB.MarkStepSent(ctx, scheduleID, ruleID, since, step, at)
}
