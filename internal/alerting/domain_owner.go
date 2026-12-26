package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"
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
	SaveRule(ctx context.Context, r Rule) error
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
		if err := e.domainRules.rules.SaveRule(ctx, next); err != nil {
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
	if err := e.domainRules.rules.SaveRule(ctx, next); err != nil {
		return true, fmt.Errorf("alerting: disable moved domain rule: %w", err)
	}
	e.logger.Info("alerting: disabled rule for moved domain", slog.String("rule_id", r.ID), slog.String("domain", host))
	if e.onAutoDisabled != nil {
		e.onAutoDisabled(ctx, next, was, next.Labels[LabelDisabledReason])
	}
	return true, nil
}
