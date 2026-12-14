// Package oncall resolves who is on call from a rotation and its overrides, and escalates unacknowledged alerts.
package oncall

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Handoff units.
const (
	HandoffDaily  = "daily"
	HandoffWeekly = "weekly"
)

// Member is one person in the rotation; ChannelID is the notification channel that reaches them.
type Member struct {
	UserID    string `json:"user_id"`
	ChannelID string `json:"channel_id,omitempty"`
}

// Override puts one person on call for a time range, ahead of the rotation.
type Override struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	ChannelID string    `json:"channel_id,omitempty"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	CreatedBy string    `json:"created_by,omitempty"`
}

// Step targets: the current person, the next person in the rotation, or a named channel.
const (
	TargetOnCall  = "oncall"
	TargetNext    = "next"
	TargetChannel = "channel"
)

// Step notifies one target once an alert has been firing unacknowledged for AfterMinutes.
type Step struct {
	AfterMinutes int    `json:"after_minutes"`
	Target       string `json:"target"`
	ChannelID    string `json:"channel_id,omitempty"`
}

// Schedule is a rotation plus its escalation policy. App limits it to one app; empty covers every alert.
type Schedule struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Timezone         string     `json:"timezone"`
	Handoff          string     `json:"handoff"`
	HandoffWeekday   int        `json:"handoff_weekday"`
	HandoffTime      string     `json:"handoff_time"`
	StartDate        string     `json:"start_date"`
	App              string     `json:"app,omitempty"`
	DefaultChannelID string     `json:"default_channel_id,omitempty"`
	Members          []Member   `json:"members"`
	Overrides        []Override `json:"overrides"`
	Steps            []Step     `json:"steps"`
	Enabled          bool       `json:"enabled"`
	CreatedBy        string     `json:"created_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// Who is the answer to "who is on call at t".
type Who struct {
	UserID    string `json:"user_id"`
	ChannelID string `json:"channel_id,omitempty"`
	Override  bool   `json:"override"`
	// Next is the person after the scheduled one, empty for a single-person rotation.
	Next Member `json:"next"`
}

// ErrNoMembers means the rotation is empty.
var ErrNoMembers = errors.New("oncall: schedule has no members")

func parseClock(s string) (int, int, error) {
	// ref: dd514f24dc07
	h, m, ok := strings.Cut(s, ":")
	hh, e1 := strconv.Atoi(h)
	mm, e2 := strconv.Atoi(m)
	if !ok || e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, fmt.Errorf("oncall: handoff time %q must be HH:MM", s)
	}
	return hh, mm, nil
}

// Validate checks the fields WhoIsOn and the escalator rely on.
func (s Schedule) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("oncall: name is required")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		return fmt.Errorf("oncall: unknown timezone %q", s.Timezone)
	}
	if s.Handoff != HandoffDaily && s.Handoff != HandoffWeekly {
		return errors.New("oncall: handoff must be daily or weekly")
	}
	if s.HandoffWeekday < 0 || s.HandoffWeekday > 6 {
		return errors.New("oncall: handoff_weekday must be 0 (Sunday) to 6")
	}
	if _, _, err := parseClock(s.HandoffTime); err != nil {
		return err
	}
	if _, err := time.Parse("2006-01-02", s.StartDate); err != nil {
		return errors.New("oncall: start_date must be YYYY-MM-DD")
	}
	prev := -1
	for _, st := range s.Steps {
		if st.Target != TargetOnCall && st.Target != TargetNext && st.Target != TargetChannel {
			return fmt.Errorf("oncall: step target %q must be oncall, next or channel", st.Target)
		}
		if st.Target == TargetChannel && st.ChannelID == "" {
			return errors.New("oncall: a channel step needs channel_id")
		}
		if st.AfterMinutes < 0 || st.AfterMinutes < prev {
			return errors.New("oncall: steps must have ascending, non-negative after_minutes")
		}
		prev = st.AfterMinutes
	}
	for _, m := range s.Members {
		if m.UserID == "" {
			return errors.New("oncall: member user_id is required")
		}
	}
	return nil
}

// WhoIsOn returns the person on call at t: an override if one covers t, else the rotation slot.
func (s Schedule) WhoIsOn(t time.Time) (Who, error) {
	if len(s.Members) == 0 {
		return Who{}, ErrNoMembers
	}
	idx, err := s.slot(t)
	if err != nil {
		return Who{}, err
	}
	sched := s.Members[idx]
	w := Who{UserID: sched.UserID, ChannelID: sched.ChannelID}
	if len(s.Members) > 1 {
		w.Next = s.Members[(idx+1)%len(s.Members)]
	}
	var best *Override
	for i := range s.Overrides {
		o := &s.Overrides[i]
		if t.Before(o.StartsAt) || !t.Before(o.EndsAt) {
			continue
		}
		if best == nil || o.StartsAt.After(best.StartsAt) {
			best = o
		}
	}
	if best != nil {
		w.UserID, w.ChannelID, w.Override = best.UserID, best.ChannelID, true
	}
	return w, nil
}

// slot counts handoffs since the first boundary on or after start_date, in calendar days so a DST change never shifts it.
func (s Schedule) slot(t time.Time) (int, error) {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return 0, fmt.Errorf("oncall: unknown timezone %q", s.Timezone)
	}
	hh, mm, err := parseClock(s.HandoffTime)
	if err != nil {
		return 0, err
	}
	start, err := time.Parse("2006-01-02", s.StartDate)
	if err != nil {
		return 0, errors.New("oncall: start_date must be YYYY-MM-DD")
	}
	local := t.In(loc)
	d := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	if time.Date(local.Year(), local.Month(), local.Day(), hh, mm, 0, 0, loc).After(t) {
		d = d.AddDate(0, 0, -1)
	}
	period := 1
	if s.Handoff == HandoffWeekly {
		period = 7
		for int(d.Weekday()) != s.HandoffWeekday {
			d = d.AddDate(0, 0, -1)
		}
		for int(start.Weekday()) != s.HandoffWeekday {
			start = start.AddDate(0, 0, 1)
		}
	}
	days := int(d.Sub(start).Hours() / 24)
	n := len(s.Members)
	idx := floorDiv(days, period) % n
	if idx < 0 {
		idx += n
	}
	return idx, nil
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}
