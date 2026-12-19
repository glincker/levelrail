package incident

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sourceAlert       = "alert"
	alertRefPrefix    = "rule:"
	alertRefSeparator = "|"
	alertTitleMax     = 140
	reopenPrefix      = "Reopened. "
)

// AlertRef is the dedup key of an automatic alert incident. app is empty for platform alerts.
func AlertRef(ruleID, app string) string {
	// ref: 158373a4cfde
	return alertRefPrefix + ruleID + alertRefSeparator + app
}

// ParseAlertRef splits an alert incident's source ref. auto is false for a hand promoted rule id.
func ParseAlertRef(ref string) (ruleID, app string, auto bool) {
	rest, ok := strings.CutPrefix(ref, alertRefPrefix)
	if !ok {
		return ref, "", false
	}
	ruleID, app, _ = strings.Cut(rest, alertRefSeparator)
	return ruleID, app, true
}

// AlertRule is the part of an alert rule the sync needs. Firing is false for a disabled rule.
type AlertRule struct {
	ID, Name, ResourceID string
	// App is empty for platform alerts.
	App         string
	Critical    bool
	Firing      bool
	FiringSince *time.Time
}

// AlertStore is the persistence AlertSync needs.
type AlertStore interface {
	ListAlertIncidents(ctx context.Context, since time.Time) ([]store.InternalStatusIncident, error)
	ListIncidentTimeline(ctx context.Context, incidentID string) ([]store.IncidentTimelineEntry, error)
	CreateInternalStatusIncident(ctx context.Context, in store.InternalStatusIncident) error
	SetStatusIncidentInternalState(ctx context.Context, id, state, by string, at time.Time) error
	AddInternalIncidentUpdate(ctx context.Context, u store.StatusIncidentUpdate, visibility, author string) error
}

// AlertPolicy is the live opt in. PerHour bounds how many incidents may be created in an hour.
type AlertPolicy struct {
	Enabled bool
	PerHour int
}

// AlertSync reconciles critical alert rule state into internal, unpublished incidents.
type AlertSync struct {
	Config Config
	Store  AlertStore
	Rules  func(ctx context.Context) ([]AlertRule, error)
	Policy func(ctx context.Context) AlertPolicy
	// Muted may be nil. It must answer true when it cannot tell.
	Muted  func(ctx context.Context, ruleID string, now time.Time) bool
	Logger *slog.Logger
	Now    func() time.Time
}

// Run sweeps until ctx ends. It schedules ticks on a timer and returns at once.
func (a *AlertSync) Run(ctx context.Context) {
	footprint.After(ctx, a.Config.SweepInterval, a.Config.SweepInterval, func(ctx context.Context) {
		if err := a.Sweep(ctx); err != nil && a.Logger != nil {
			a.Logger.Error("alert incident sweep failed", slog.String("error", err.Error()))
		}
	})
}

func (a *AlertSync) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now().UTC()
}

// Sweep resolves incidents whose alert stopped firing, then opens ones for firing critical rules.
// Resolving runs even when the setting is off so nothing is left open forever.
func (a *AlertSync) Sweep(ctx context.Context) error {
	now := a.now()
	rules, err := a.Rules(ctx)
	if err != nil {
		return fmt.Errorf("list rules: %w", err)
	}
	firing := map[string]bool{}
	since := now.Add(-max(a.Config.ReopenWindow, time.Hour))
	for _, r := range rules {
		firing[r.ID] = r.Firing
		// Reach back to the start of every live firing, so a person's resolve is still seen.
		if firing[r.ID] && r.FiringSince != nil && r.FiringSince.Before(since) {
			since = *r.FiringSince
		}
	}
	incs, err := a.Store.ListAlertIncidents(ctx, since)
	if err != nil {
		return err
	}
	var errs []error
	open, recent := 0, 0
	for _, inc := range incs {
		ruleID, _, auto := ParseAlertRef(inc.SourceRef)
		if auto && !inc.CreatedAt.Before(now.Add(-time.Hour)) {
			recent++
		}
		if inc.InternalState == store.IncidentStateResolved {
			continue
		}
		if auto && !firing[ruleID] {
			errs = append(errs, a.resolve(ctx, inc.ID, now))
			continue
		}
		open++
	}
	policy := a.Policy(ctx)
	if !policy.Enabled {
		return errors.Join(errs...)
	}
	for _, r := range rules {
		if !r.Firing || !r.Critical {
			continue
		}
		if a.Muted != nil && a.Muted(ctx, r.ID, now) {
			continue
		}
		ref := AlertRef(r.ID, r.App)
		note := fmt.Sprintf("Critical alert %s is firing on %s", r.Name, r.ResourceID)
		var prior *store.InternalStatusIncident
		handled := false
		for i, inc := range incs {
			if inc.SourceRef != ref && inc.SourceRef != r.ID {
				continue
			}
			switch {
			case inc.InternalState != store.IncidentStateResolved:
				handled = true
				errs = append(errs, a.noteOnce(ctx, inc.ID, note, now))
			case r.FiringSince != nil && inc.InternalResolvedAt != nil && !inc.InternalResolvedAt.Before(*r.FiringSince):
				// A person closed it during this same firing, so it stays closed.
				handled = true
			case inc.SourceRef == ref && inc.InternalResolvedAt != nil && !inc.InternalResolvedAt.Before(now.Add(-a.Config.ReopenWindow)):
				prior = &incs[i]
			}
			if handled {
				break
			}
		}
		if handled {
			continue
		}
		if open >= a.Config.OpenMax || (prior == nil && recent >= policy.PerHour) {
			if a.Logger != nil {
				a.Logger.Warn("alert incident limit reached, not opening", slog.String("rule_id", r.ID))
			}
			continue
		}
		if prior != nil {
			if err := a.Store.SetStatusIncidentInternalState(ctx, prior.ID, store.IncidentStateTriggered, systemAuthor, now); err != nil {
				errs = append(errs, err)
				continue
			}
			open++
			errs = append(errs, a.reopenNote(ctx, prior.ID, note, now))
			continue
		}
		if err := a.create(ctx, r, ref, note, now); err != nil {
			errs = append(errs, err)
			continue
		}
		open++
		recent++
	}
	return errors.Join(errs...)
}

func (a *AlertSync) create(ctx context.Context, r AlertRule, ref, note string, now time.Time) error {
	title := []rune("Alert: " + r.Name)
	if len(title) > alertTitleMax {
		title = title[:alertTitleMax]
	}
	in := store.InternalStatusIncident{
		StatusIncident: store.StatusIncident{ID: newID("inc_"), Kind: incidentKind, Title: string(title), Status: statusOpen, Impact: impactDefault,
			StartsAt: now},
		StatusIncidentInternal: store.StatusIncidentInternal{Source: sourceAlert, SourceRef: ref, InternalState: store.IncidentStateTriggered},
	}
	if err := a.Store.CreateInternalStatusIncident(ctx, in); err != nil {
		return err
	}
	return a.note(ctx, in.ID, statusOpen, note, now)
}

func (a *AlertSync) resolve(ctx context.Context, id string, now time.Time) error {
	if err := a.Store.SetStatusIncidentInternalState(ctx, id, store.IncidentStateResolved, systemAuthor, now); err != nil {
		return err
	}
	return a.note(ctx, id, updateResolved, "The alert resolved, so this incident was closed automatically", now)
}

func (a *AlertSync) noteOnce(ctx context.Context, id, body string, now time.Time) error {
	entries, err := a.Store.ListIncidentTimeline(ctx, id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(entries, func(e store.IncidentTimelineEntry) bool { return strings.HasSuffix(e.Body, body) }) {
		return nil
	}
	return a.note(ctx, id, statusOpen, body, now)
}

func (a *AlertSync) reopenNote(ctx context.Context, id, note string, now time.Time) error {
	entries, err := a.Store.ListIncidentTimeline(ctx, id)
	if err != nil {
		return err
	}
	limit := a.Config.ReopenNotesPerHour
	if limit <= 0 {
		limit = DefaultReopenNotesPerHour
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Body, reopenPrefix) && e.CreatedAt.After(now.Add(-time.Hour)) {
			n++
		}
	}
	if n >= limit {
		return nil
	}
	return a.note(ctx, id, statusOpen, reopenPrefix+note, now)
}

func (a *AlertSync) note(ctx context.Context, id, status, body string, now time.Time) error {
	u := store.StatusIncidentUpdate{ID: newID("iu_"), IncidentID: id, Status: status, Body: body, CreatedAt: now}
	return a.Store.AddInternalIncidentUpdate(ctx, u, store.UpdateVisibilityInternal, systemAuthor)
}
