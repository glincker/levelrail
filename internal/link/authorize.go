package link

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// Reason is why a request was refused.
type Reason string

// Refusal reasons. NotAvailable covers missing and unselected targets alike, so a peer cannot tell them apart.
const (
	ReasonUnknownLink  Reason = "unknown_link"
	ReasonNotActive    Reason = "link_not_active"
	ReasonLocked       Reason = "emergency_locked"
	ReasonInvalid      Reason = "invalid_request"
	ReasonExpired      Reason = "request_expired"
	ReasonRepeated     Reason = "request_repeated"
	ReasonTooMany      Reason = "too_many_requests"
	ReasonNotAvailable Reason = "not_available"
)

// Refusal is returned for every request that is not allowed.
type Refusal struct{ Reason Reason }

func (r *Refusal) Error() string {
	if r.Reason == ReasonExpired {
		return "link request refused: request_expired (check the clocks of both servers)"
	}
	return "link request refused: " + string(r.Reason)
}

// Request is one typed request a peer sent. There is no general "call this API" request.
type Request struct {
	LinkID    string
	RequestID string
	ExpiresAt time.Time
	// Kind is a grant kind: status or deploy-existing.
	Kind string
	// Project limits a status request to one project; empty asks for every granted one.
	Project string
	App     string
	// RemoteUser is what the peer says about its user. It is recorded as a claim and never trusted.
	RemoteUser string
}

// Decision is what an allowed request may touch.
type Decision struct {
	// Projects lists the project ids a status reply may contain.
	Projects []string
	App      string
	// Incarnation pins the deploy to the life of the app that was granted.
	Incarnation string
	// NeedsApproval is true when an admin here must approve this deploy first.
	NeedsApproval bool
}

var requestIDPattern = lazyre.New(`^[A-Za-z0-9_-]{16,64}$`)

// Authorize makes the final check on a peer request. Any store or audit failure refuses it.
func (s *Service) Authorize(ctx context.Context, r Request) (Decision, error) {
	now := s.now()
	var d Decision
	var reason Reason
	err := s.DB.DecideLinkRequest(ctx, store.LinkRequest{LinkID: r.LinkID, RequestID: r.RequestID, Kind: r.Kind, ExpiresAt: r.ExpiresAt}, now,
		func(f store.LinkRequestFacts) (bool, *store.AuditEntry, error) {
			d, reason = evaluate(r, f, s.Limits, now)
			entry, err := s.decisionAudit(r, f, d, reason)
			return reason == "", entry, err
		})
	if errors.Is(err, store.ErrLinkNotFound) {
		return Decision{}, &Refusal{Reason: ReasonUnknownLink}
	}
	if err != nil {
		return Decision{}, fmt.Errorf("link: authorize: %w", err)
	}
	if reason != "" {
		return Decision{}, &Refusal{Reason: reason}
	}
	return d, nil
}

// Recheck confirms at execution time that the link, lock and grant behind a deploy decision still allow it.
// A decision that needed no approval is refused once the grant asks for one.
func (s *Service) Recheck(ctx context.Context, linkID string, d Decision) error {
	f, err := s.DB.LinkExecutionFacts(ctx, linkID)
	if errors.Is(err, store.ErrLinkNotFound) {
		return &Refusal{Reason: ReasonUnknownLink}
	}
	if err != nil {
		return fmt.Errorf("link: recheck: %w", err)
	}
	reason := recheck(d, f)
	if reason == "" {
		return nil
	}
	return s.refuseAtRecheck(ctx, f.Link, reason, map[string]string{"app": claim(d.App), "kind": store.LinkGrantDeployExisting})
}

// refuseAtRecheck audits a refusal made after the first decision and returns it.
func (s *Service) refuseAtRecheck(ctx context.Context, l store.Link, reason Reason, detail map[string]string) error {
	detail["reason"] = string(reason)
	e, err := s.audit(peerActor(l), AuditRefused, l.ID, 403, detail)
	if err == nil {
		err = s.DB.SaveAuditEntry(ctx, e)
	}
	if err != nil {
		return fmt.Errorf("link: recheck: %w", err)
	}
	return &Refusal{Reason: reason}
}

// recheckStatus refuses a status whose link or grants no longer allow every project in it.
func (s *Service) recheckStatus(ctx context.Context, linkID string, d Decision) error {
	f, err := s.DB.LinkExecutionFacts(ctx, linkID)
	if errors.Is(err, store.ErrLinkNotFound) {
		return &Refusal{Reason: ReasonUnknownLink}
	}
	if err != nil {
		return fmt.Errorf("link: recheck status: %w", err)
	}
	reason := statusReason(d, f)
	if reason == "" {
		return nil
	}
	return s.refuseAtRecheck(ctx, f.Link, reason, map[string]string{"kind": store.LinkGrantStatus})
}

func statusReason(d Decision, f store.LinkRequestFacts) Reason {
	switch {
	case f.Link.State != store.LinkActive:
		return ReasonNotActive
	case f.Locked:
		return ReasonLocked
	}
	now, _ := evaluateStatus(Request{}, f.Grants)
	for _, p := range d.Projects {
		if !slices.Contains(now.Projects, p) {
			return ReasonNotAvailable
		}
	}
	return ""
}

func recheck(d Decision, f store.LinkRequestFacts) Reason {
	switch {
	case f.Link.State != store.LinkActive:
		return ReasonNotActive
	case f.Locked:
		return ReasonLocked
	}
	for _, g := range f.Grants {
		if g.Kind == store.LinkGrantDeployExisting && g.Target == d.App && d.Incarnation != "" && g.Incarnation() == d.Incarnation &&
			(d.NeedsApproval || g.Mode == store.LinkModeAuto) {
			return ""
		}
	}
	return ReasonNotAvailable
}

// evaluate is the whole permission rule. An empty reason means allowed.
func evaluate(r Request, f store.LinkRequestFacts, lim Limits, now time.Time) (Decision, Reason) {
	switch {
	case f.InWindow > lim.RequestsPerMinute:
		return Decision{}, ReasonTooMany
	case f.Link.State != store.LinkActive:
		return Decision{}, ReasonNotActive
	case f.Locked:
		return Decision{}, ReasonLocked
	case !requestIDPattern.MatchString(r.RequestID):
		return Decision{}, ReasonInvalid
	case !now.Before(r.ExpiresAt), r.ExpiresAt.After(now.Add(lim.RequestTTL)):
		return Decision{}, ReasonExpired
	case f.Repeated:
		return Decision{}, ReasonRepeated
	}
	switch r.Kind {
	case store.LinkGrantStatus:
		return evaluateStatus(r, f.Grants)
	case store.LinkGrantDeployExisting:
		for _, g := range f.Grants {
			if g.Kind == store.LinkGrantDeployExisting && r.App != "" && g.Target == r.App {
				// Anything but an explicit auto asks, so an unknown mode is never the wider one.
				return Decision{App: r.App, Incarnation: g.Incarnation(), NeedsApproval: g.Mode != store.LinkModeAuto}, ""
			}
		}
		return Decision{}, ReasonNotAvailable
	}
	return Decision{}, ReasonInvalid
}

func evaluateStatus(r Request, grants []store.LinkGrant) (Decision, Reason) {
	projects := []string{}
	for _, g := range grants {
		if g.Kind == store.LinkGrantStatus && (r.Project == "" || g.Target == r.Project) {
			projects = append(projects, g.Target)
		}
	}
	if r.Project != "" && len(projects) == 0 {
		return Decision{}, ReasonNotAvailable
	}
	return Decision{Projects: projects}, ""
}

// decisionAudit records refusals and deploys, allowed or waiting for approval. Requests over the limit are recorded once per minute,
// so a noisy peer cannot fill the audit log.
func (s *Service) decisionAudit(r Request, f store.LinkRequestFacts, d Decision, reason Reason) (*store.AuditEntry, error) {
	action, status := AuditRefused, 403
	switch {
	case reason == ReasonTooMany && f.InWindow > s.Limits.RequestsPerMinute+1:
		return nil, nil
	case reason == "" && r.Kind != store.LinkGrantDeployExisting:
		return nil, nil
	case reason == "":
		action, status = AuditDeploy, 202
		if d.NeedsApproval {
			action = AuditNeedsApproval
		}
	}
	detail := map[string]string{"request_id": claim(r.RequestID), "kind": claim(r.Kind), "claimed_user": claim(r.RemoteUser)}
	if r.App != "" {
		detail["app"] = claim(r.App)
	}
	if r.Project != "" {
		detail["project"] = claim(r.Project)
	}
	if reason != "" {
		detail["reason"] = string(reason)
	}
	e, err := s.audit(peerActor(f.Link), action, f.Link.ID, status, detail)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// claim makes peer text safe and short enough to store.
func claim(v string) string {
	v = identity.Sanitize(v)
	if r := []rune(v); len(r) > maxNameRunes {
		return string(r[:maxNameRunes])
	}
	return v
}

// deployServer is an engine that can say whether deploys over a link are served here.
type deployServer interface{ ServesDeploy() bool }

// checkDeployGrants refuses deploy access while nothing here would serve it, so a grant never widens later on its own.
// Without a working engine the store already allows only a reduction of stored grants.
func (s *Service) checkDeployGrants(grants []store.LinkGrant) error {
	if e, ok := s.engine().(deployServer); !ok || e.ServesDeploy() {
		return nil
	}
	for _, g := range grants {
		if g.Kind == store.LinkGrantDeployExisting {
			return fmt.Errorf("%w: deploying over a link is not available yet", ErrInvalidGrant)
		}
	}
	return nil
}

// normalizeGrants checks grants and fills the safe defaults: deploys ask every time unless auto was chosen.
func normalizeGrants(in []store.LinkGrant, by string) ([]store.LinkGrant, error) {
	seen := map[string]bool{}
	out := make([]store.LinkGrant, 0, len(in))
	for _, g := range in {
		switch {
		case g.Target == "":
			return nil, fmt.Errorf("%w: a project or app is required", ErrInvalidGrant)
		case g.Kind == store.LinkGrantStatus && g.Mode == "":
		case g.Kind == store.LinkGrantDeployExisting && g.Mode == "":
			g.Mode = store.LinkModeAsk
		case g.Kind == store.LinkGrantDeployExisting && (g.Mode == store.LinkModeAsk || g.Mode == store.LinkModeAuto):
		default:
			return nil, fmt.Errorf("%w: kind %q with mode %q is not supported", ErrInvalidGrant, g.Kind, g.Mode)
		}
		key := g.Kind + "\x00" + g.Target
		if seen[key] {
			return nil, fmt.Errorf("%w: %q is listed twice for %s", ErrInvalidGrant, g.Target, g.Kind)
		}
		seen[key] = true
		g.GrantedBy = by
		out = append(out, g)
	}
	return out, nil
}

func grantSummary(grants []store.LinkGrant) string {
	parts := make([]string, 0, len(grants))
	for _, g := range grants {
		p := g.Kind + ":" + g.Target
		if g.Mode != "" {
			p += ":" + g.Mode
		}
		parts = append(parts, p)
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}
