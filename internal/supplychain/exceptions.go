package supplychain

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Exception lets one finding of one app pass the gate until ExpiresAt.
type Exception struct {
	ID        string
	App       string
	VulnID    string
	Owner     string
	Reason    string
	ExpiresAt time.Time
	CreatedAt time.Time
	CreatedBy string
}

// Expired reports whether the exception no longer applies at now.
func (e Exception) Expired(now time.Time) bool { return !e.ExpiresAt.After(now) }

// ExceptionInput is what a caller supplies; every field is required.
type ExceptionInput struct {
	VulnID    string
	Owner     string
	Reason    string
	ExpiresAt time.Time
}

const (
	defaultExceptionMaxDays = 90
	maxExceptionOwner       = 120
	maxExceptionReason      = 500
	maxExceptionsPerApp     = 200
)

var vulnIDPattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._:-]{2,63}$`)

// ExceptionMaxDays is the longest an exception may run, from the runtime setting.
func (s *Service) ExceptionMaxDays(ctx context.Context) int {
	if s.deps.Live == nil {
		return defaultExceptionMaxDays
	}
	if n := s.deps.Live.Int(ctx, runtimesettings.KeyScanExceptionMaxDays); n > 0 {
		return n
	}
	return defaultExceptionMaxDays
}

// CreateException validates and stores an exception. Expiry is mandatory and capped.
func (s *Service) CreateException(ctx context.Context, app string, in ExceptionInput, actor string) (Exception, error) {
	in.VulnID = strings.TrimSpace(in.VulnID)
	in.Owner = strings.TrimSpace(in.Owner)
	in.Reason = strings.TrimSpace(in.Reason)
	now := s.now()
	switch {
	case !vulnIDPattern.MatchString(in.VulnID) || !advisoryID.MatchString(in.VulnID):
		return Exception{}, fmt.Errorf("%w: vuln_id must be a vulnerability id such as CVE-2024-12345", ErrInvalid)
	case in.Owner == "" || len(in.Owner) > maxExceptionOwner:
		return Exception{}, fmt.Errorf("%w: owner is required and at most %d characters", ErrInvalid, maxExceptionOwner)
	case in.Reason == "" || len(in.Reason) > maxExceptionReason:
		return Exception{}, fmt.Errorf("%w: reason is required and at most %d characters", ErrInvalid, maxExceptionReason)
	case in.ExpiresAt.IsZero() || !in.ExpiresAt.After(now):
		return Exception{}, fmt.Errorf("%w: expires_at is required and must be in the future", ErrInvalid)
	}
	maxDays := s.ExceptionMaxDays(ctx)
	if in.ExpiresAt.After(now.AddDate(0, 0, maxDays)) {
		return Exception{}, fmt.Errorf("%w: expires_at is more than %d days away (setting supply_chain.exception_max_days)", ErrInvalid, maxDays)
	}
	existing, err := s.deps.Store.ListExceptions(ctx, app)
	if err != nil {
		return Exception{}, err
	}
	if len(existing) >= maxExceptionsPerApp {
		replaces := false
		for _, e := range existing {
			replaces = replaces || strings.EqualFold(e.VulnID, in.VulnID)
		}
		if !replaces {
			return Exception{}, fmt.Errorf("%w: at most %d exceptions per app, delete expired ones first", ErrInvalid, maxExceptionsPerApp)
		}
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return s.deps.Store.SaveException(ctx, Exception{
		ID: "exc_" + hex.EncodeToString(b[:]), App: app, VulnID: strings.ToUpper(in.VulnID), Owner: in.Owner, Reason: in.Reason,
		ExpiresAt: in.ExpiresAt.UTC(), CreatedAt: now.UTC(), CreatedBy: actor,
	})
}

// DeleteException removes one exception of app; it reports whether one existed.
func (s *Service) DeleteException(ctx context.Context, app, id string) (Exception, bool, error) {
	list, err := s.deps.Store.ListExceptions(ctx, app)
	if err != nil {
		return Exception{}, false, err
	}
	for _, e := range list {
		if e.ID != id {
			continue
		}
		ok, err := s.deps.Store.DeleteException(ctx, app, id)
		return e, ok, err
	}
	return Exception{}, false, nil
}

// Exceptions lists the exceptions of app, soonest expiry first.
func (s *Service) Exceptions(ctx context.Context, app string) ([]Exception, error) {
	return s.deps.Store.ListExceptions(ctx, app)
}

// ExpiredExceptions lists exceptions of every listed app that have lapsed, for the attention feed.
func (s *Service) ExpiredExceptions(ctx context.Context, apps []string) ([]Exception, error) {
	var out []Exception
	for _, app := range apps {
		list, err := s.deps.Store.ListExceptions(ctx, app)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			if e.Expired(s.now()) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// exceptionsFor returns the finding IDs of scan covered by a live exception and those whose exception lapsed.
func (s *Service) exceptionsFor(ctx context.Context, app string, scan *ScanSummary) (excepted []Exception, expired []string) {
	if scan == nil || len(scan.Gating) == 0 {
		return nil, nil
	}
	list, err := s.deps.Store.ListExceptions(ctx, app)
	if err != nil {
		s.log.Warn("supplychain: load exceptions failed, none applied", "app", app, "error", err.Error())
		return nil, nil
	}
	present := map[string]bool{}
	for _, g := range scan.Gating {
		present[strings.ToUpper(g.ID)] = true
	}
	now := s.now()
	for _, e := range list {
		if !present[strings.ToUpper(e.VulnID)] {
			continue
		}
		if e.Expired(now) {
			expired = append(expired, e.VulnID)
			continue
		}
		excepted = append(excepted, e)
	}
	sort.Strings(expired)
	return excepted, expired
}

// withoutExcepted returns a copy of scan with excepted findings taken out of the counts.
func withoutExcepted(scan *ScanSummary, excepted []Exception) *ScanSummary {
	if scan == nil || len(excepted) == 0 {
		return scan
	}
	live := map[string]bool{}
	for _, e := range excepted {
		live[strings.ToUpper(e.VulnID)] = true
	}
	out := *scan
	for _, g := range scan.Gating {
		if live[strings.ToUpper(g.ID)] {
			out.Counts.sub(g.Severity)
		}
	}
	return &out
}

func (c *Counts) sub(sev string) {
	switch sev {
	case SeverityCritical:
		c.Critical--
	case SeverityHigh:
		c.High--
	default:
		c.Unknown--
	}
}

func annotateExceptions(reason string, excepted []Exception, expired []string) string {
	var parts []string
	if len(excepted) > 0 {
		ids := make([]string, len(excepted))
		for i, e := range excepted {
			ids[i] = e.VulnID + " (owner " + e.Owner + ", until " + e.ExpiresAt.UTC().Format("2006-01-02") + ")"
		}
		parts = append(parts, "excepted: "+strings.Join(ids, ", "))
	}
	if len(expired) > 0 {
		parts = append(parts, "expired exceptions ignored: "+strings.Join(expired, ", "))
	}
	if len(parts) == 0 {
		return reason
	}
	if reason == "" {
		return strings.Join(parts, "; ")
	}
	return reason + "; " + strings.Join(parts, "; ")
}
