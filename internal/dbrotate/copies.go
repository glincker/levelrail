package dbrotate

import (
	"context"
	"log/slog"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Why a scheduled rotation waits. Stored on the row next to the failure reasons.
const (
	ReasonCopies    = "password_copies"
	ReasonCopyCheck = "copy_check_failed"
	ReasonProtected = "protected_apps"
	ReasonEmergency = "emergency_lock"
)

// Gate decides whether the schedule may rotate a database without a person.
type Gate interface {
	// Hold returns one of the waiting reasons, or "" when the rotation may run.
	Hold(ctx context.Context, database string) (string, error)
}

func waitingReason(reason string) bool {
	// ref: 63b6fafdd118
	return reason == ReasonCopies || reason == ReasonCopyCheck || reason == ReasonProtected || reason == ReasonEmergency
}

// Waiting returns why the schedule of rec does not rotate, or "".
func Waiting(rec store.DatabasePasswordRotation) string {
	if rec.IntervalDays > 0 && rec.State != store.DBPasswordRotationPending && waitingReason(rec.LastError) {
		return rec.LastError
	}
	return ""
}

// waits records and reports that a scheduled rotation of rec must wait. A check that fails waits too.
func (s *Service) waits(ctx context.Context, rec store.DatabasePasswordRotation) bool {
	if s.Gate == nil {
		return false
	}
	reason, err := s.Gate.Hold(ctx, rec.Database)
	if err != nil {
		s.log().Warn("dbrotate: check before a scheduled rotation failed, it waits", slog.String("database", rec.Database), slog.String("error", err.Error()))
		reason = ReasonCopyCheck
	}
	// The check is slow: a rotation may have started or finished since rec was read.
	defer s.lock(rec.Database)()
	now, err := s.Store.GetDatabasePasswordRotation(ctx, rec.Database)
	if err != nil {
		s.log().Warn("dbrotate: read rotation failed", slog.String("database", rec.Database), slog.String("error", err.Error()))
		return true
	}
	if now.State == store.DBPasswordRotationPending || !now.LastRotatedAt.Equal(rec.LastRotatedAt) {
		return true
	}
	// A failed rotation keeps its reason, it matters more than the wait.
	if now.State != store.DBPasswordRotationFailed && now.LastError != reason && (reason != "" || waitingReason(now.LastError)) {
		s.log().Info("dbrotate: scheduled rotation wait changed", slog.String("database", rec.Database), slog.String("reason", reason))
		s.mark(ctx, rec.Database, store.DBPasswordRotationIdle, reason)
	}
	return reason != ""
}

// clearWaiting forgets why an older schedule waited. The next pass finds the reason again if it still holds.
func (s *Service) clearWaiting(ctx context.Context, name string) {
	defer s.lock(name)()
	rec, err := s.Store.GetDatabasePasswordRotation(ctx, name)
	if err == nil && rec.State != store.DBPasswordRotationPending && rec.State != store.DBPasswordRotationFailed && waitingReason(rec.LastError) {
		s.mark(ctx, name, store.DBPasswordRotationIdle, "")
	}
}

// LinkForm is the address a database link resolves to. Only a value in exactly this form can become a link.
type LinkForm struct {
	Scheme, User, Path string
	Hosts              []string
	Port, Query        string
	// PoolerPort is set while a pooler answers "url". DirectField then reaches the database itself, "" when none does.
	PoolerPort, DirectField string
}

// HoldsPassword reports whether value carries password, plain or URL encoded. A weak password is only
// recognised inside an address of this database: anywhere else an equal value says nothing.
func (f LinkForm) HoldsPassword(value, password string, weak bool) bool {
	if value == "" || password == "" {
		return false
	}
	if weak {
		u, err := url.Parse(value)
		if err != nil || !f.ours(u) {
			return false
		}
		pw, ok := u.User.Password()
		return ok && pw == password
	}
	if strings.Contains(value, password) {
		return true
	}
	for _, unescape := range []func(string) (string, error){url.PathUnescape, url.QueryUnescape} {
		if plain, err := unescape(value); err == nil && strings.Contains(plain, password) {
			return true
		}
	}
	// A stray percent sign elsewhere in the value stops the decoding above.
	return strings.Contains(value, url.PathEscape(password)) || strings.Contains(value, url.QueryEscape(password))
}

// Field returns the link field that gives an app the same value, or "" when no link does.
func (f LinkForm) Field(value, password string) string {
	if value == password {
		return "password"
	}
	u, err := url.Parse(value)
	if err != nil || u.User == nil || !f.ours(u) || u.Fragment != "" {
		return ""
	}
	if pw, _ := u.User.Password(); pw != password || u.Scheme != f.Scheme || u.User.Username() != f.User || u.Path != f.Path {
		return ""
	}
	if f.PoolerPort != "" && u.Port() == f.PoolerPort {
		// The pooler is reached without TLS, so its address carries no options.
		if u.RawQuery == "" {
			return "url"
		}
		return ""
	}
	if (u.Port() != "" && u.Port() != f.Port) || !sameQuery(u.RawQuery, f.Query) {
		return ""
	}
	if f.PoolerPort != "" {
		return f.DirectField
	}
	return "url"
}

func (f LinkForm) ours(u *url.URL) bool {
	return u.Host != "" && slices.ContainsFunc(f.Hosts, func(h string) bool { return strings.EqualFold(h, u.Hostname()) })
}

func sameQuery(a, b string) bool {
	qa, errA := url.ParseQuery(a)
	qb, errB := url.ParseQuery(b)
	return errA == nil && errB == nil && qa.Encode() == qb.Encode()
}
