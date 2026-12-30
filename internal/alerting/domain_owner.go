package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// LabelDomainOwner records which app served the host when the rule was first evaluated.
	LabelDomainOwner = "domain_owner"
	// LabelDisabledReason says why the platform turned a rule off.
	LabelDisabledReason = "disabled_reason"
)

// DomainOwnerSource names the app serving a host.
type DomainOwnerSource interface {
	DomainAppOwnerOf(ctx context.Context, domain string) (app string, found bool, err error)
}

type domainRuleSaver interface {
	GetRule(ctx context.Context, id string) (*Rule, error)
	ReplaceRule(ctx context.Context, prev, next Rule) (bool, error)
}

type domainRuleDeps struct {
	owners DomainOwnerSource
	rules  domainRuleSaver
}

// SetDomainOwners retires a domain rule once its host leaves the app it was created for.
func (e *Engine) SetDomainOwners(owners DomainOwnerSource, rules domainRuleSaver) {
	// ref: 0baabac0c466
	e.domainRules = domainRuleDeps{owners: owners, rules: rules}
}

// DatabaseOwnerSource reads what decides whether an app still links a database.
type DatabaseOwnerSource interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

type databaseRuleDeps struct {
	owners DatabaseOwnerSource
	rules  domainRuleSaver
}

// SetDatabaseOwners retires a database rule once its owner app stops linking the database.
func (e *Engine) SetDatabaseOwners(owners DatabaseOwnerSource, rules domainRuleSaver) {
	e.dbRules = databaseRuleDeps{owners: owners, rules: rules}
}

// orphanReason says why a database rule has lost its authority, or "" while its owner still links it.
func (e *Engine) orphanReason(ctx context.Context, app, db string) (string, error) {
	if app == "" {
		return "no app owns this database rule", nil
	}
	svc, err := e.dbRules.owners.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Sprintf("app %s no longer exists", app), nil
	}
	if err != nil {
		return "", fmt.Errorf("alerting: load app %q: %w", app, err)
	}
	_, err = e.dbRules.owners.GetDesiredDatabase(ctx, db)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return fmt.Sprintf("database %s no longer exists", db), nil
	}
	if err != nil {
		return "", fmt.Errorf("alerting: load database %q: %w", db, err)
	}
	if !slices.Contains(svc.DatabaseRefs(), db) {
		return fmt.Sprintf("app %s no longer links database %s", app, db), nil
	}
	return "", nil
}

// retireOrphanDatabaseRule is level-triggered, so unlink, app deletion and database deletion are all covered.
func (e *Engine) retireOrphanDatabaseRule(ctx context.Context, r Rule, now time.Time) (bool, error) {
	db, ok := strings.CutPrefix(r.ResourceID, dbauthz.ResourcePrefix)
	if !ok || e.dbRules.owners == nil || e.dbRules.rules == nil {
		return false, nil
	}
	reason, err := e.orphanReason(ctx, r.OwnerApp, db)
	if err != nil || reason == "" {
		return false, err
	}
	// Re-read so a user edit saved during this tick is not overwritten.
	cur, err := e.dbRules.rules.GetRule(ctx, r.ID)
	if err != nil {
		return true, fmt.Errorf("alerting: reload database rule: %w", err)
	}
	// State is cleared first: a failed save leaves the rule enabled and retried.
	if err := e.rules.UpdateState(ctx, r.ID, nil, nil, false, now, nil); err != nil {
		return true, fmt.Errorf("alerting: clear orphaned database rule: %w", err)
	}
	next := *cur
	next.Enabled = false
	next.Labels = maps.Clone(cur.Labels)
	if next.Labels == nil {
		next.Labels = map[string]string{}
	}
	next.Labels[LabelDisabledReason] = reason
	replaced, err := e.dbRules.rules.ReplaceRule(ctx, *cur, next)
	if err != nil {
		return true, fmt.Errorf("alerting: disable orphaned database rule: %w", err)
	}
	// Edited or deleted since the reload: the next tick decides again.
	if !replaced {
		return true, nil
	}
	e.logger.Info("alerting: disabled orphaned database rule", slog.String("rule_id", r.ID), slog.String("database", db))
	if e.onAutoDisabled != nil {
		e.onAutoDisabled(ctx, next, r.OwnerApp, reason)
	}
	return true, nil
}

// SetOnAutoDisabled reports each rule the platform turns off by itself; app is its former owner.
func (e *Engine) SetOnAutoDisabled(fn func(ctx context.Context, r Rule, app, reason string)) {
	e.onAutoDisabled = fn
}

// retireMovedDomainRule is level-triggered, so every route that moves a host is covered.
// A failed lookup or a host with no owner right now (detach, edit, rename) changes nothing.
func (e *Engine) retireMovedDomainRule(ctx context.Context, r Rule, now time.Time) (bool, error) {
	host, ok := strings.CutPrefix(r.ResourceID, "domain:")
	if !ok || e.domainRules.owners == nil || e.domainRules.rules == nil {
		return false, nil
	}
	owner, found, err := e.domainRules.owners.DomainAppOwnerOf(ctx, host)
	if err != nil {
		return false, fmt.Errorf("alerting: owner of domain %q: %w", host, err)
	}
	was := r.Labels[LabelDomainOwner]
	// A rule the user turned back on adopts the current owner instead of being retired again.
	reenabled := r.Labels[LabelDisabledReason] != ""
	if !found || (was == owner && !reenabled) {
		return false, nil
	}
	// Re-read so a user edit saved during this tick is not overwritten.
	cur, err := e.domainRules.rules.GetRule(ctx, r.ID)
	if err != nil {
		return false, fmt.Errorf("alerting: reload domain rule: %w", err)
	}
	next := *cur
	// A paused channel must not switch the rule off for good.
	next.Enabled = cur.OwnEnabled
	next.Labels = maps.Clone(cur.Labels)
	if next.Labels == nil {
		next.Labels = map[string]string{}
	}
	if was == "" || reenabled {
		next.Labels[LabelDomainOwner] = owner
		delete(next.Labels, LabelDisabledReason)
		// A lost race is retried on the next tick.
		if _, err := e.domainRules.rules.ReplaceRule(ctx, *cur, next); err != nil {
			return false, fmt.Errorf("alerting: record domain owner: %w", err)
		}
		return false, nil
	}
	// State is cleared first: a failed save leaves the rule enabled and retried.
	if err := e.rules.UpdateState(ctx, r.ID, nil, nil, false, now, nil); err != nil {
		return true, fmt.Errorf("alerting: clear moved domain rule: %w", err)
	}
	next.Enabled = false
	next.Labels[LabelDisabledReason] = fmt.Sprintf("domain %s is no longer served by app %s", host, was)
	replaced, err := e.domainRules.rules.ReplaceRule(ctx, *cur, next)
	if err != nil {
		return true, fmt.Errorf("alerting: disable moved domain rule: %w", err)
	}
	if !replaced {
		return true, nil
	}
	e.logger.Info("alerting: disabled rule for moved domain", slog.String("rule_id", r.ID), slog.String("domain", host))
	if e.onAutoDisabled != nil {
		e.onAutoDisabled(ctx, next, was, next.Labels[LabelDisabledReason])
	}
	return true, nil
}
