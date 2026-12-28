// tag: 833261ddeb8b

package alerting

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// History event names.
const (
	EventFired      = "fired"
	EventResolved   = "resolved"
	EventFlapping   = "flapping"
	EventFlapEnded  = "flap_ended"
	EventGroupFlush = "group"
)

// History outcome names: what happened to the notification.
const (
	OutcomeSent        = "sent"
	OutcomeSilenced    = "silenced"
	OutcomeGrouped     = "grouped"
	OutcomeInhibited   = "inhibited"
	OutcomeFailed      = "failed"
	OutcomeRateLimited = "ratelimited"
	OutcomeFlapping    = "flapping"
	OutcomeSkipped     = "skipped"
	OutcomeQuiet       = "quiet_hours"
)

// HistoryEntry is one alert state change and what became of its notification.
type HistoryEntry struct {
	ID         string
	At         time.Time
	RuleID     string
	RuleName   string
	RuleKind   string
	ResourceID string
	App        string
	Node       string
	Severity   string
	Event      string
	Outcome    string
	Detail     string
	SilenceID  string
	ChannelID  string
	Error      string
	// Scope is the resource a server warning is about, such as "database:main". Empty on every other kind of row.
	Scope string
	// Cert is set on cert_expiry entries; older rows have none.
	Cert *CertPayload
}

// HistoryFilter narrows ListHistory. Zero fields match everything.
type HistoryFilter struct {
	App string
	// Apps, when non-nil, keeps only rows of these apps; empty matches nothing.
	Apps    []string
	RuleID  string
	Outcome string
	Event   string
	// ChannelID keeps only rows of this notification channel.
	ChannelID string
	Since     time.Time
	Before    *time.Time
	Limit     int
}

// NewHistoryID generates a random history identifier.
func NewHistoryID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("alerting: generate history id: %w", err)
	}
	return "ah_" + hex.EncodeToString(b), nil
}

// RecordHistory appends one entry. Insert-only.
func (db *DB) RecordHistory(ctx context.Context, e HistoryEntry) error {
	if e.ID == "" {
		id, err := NewHistoryID()
		if err != nil {
			return err
		}
		e.ID = id
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if e.Event == EventResolved {
		ok, err := db.ResolveAllowed(ctx, e.RuleID, e.ResourceID, Kind(e.RuleKind))
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	// Detail carries notice text and Error a delivery failure, both can echo a registered value.
	e.Detail, e.Error = secretmask.Mask(e.Detail), RedactDeliveryError(e.Error)
	certJSON, err := encodeCertPayload(e.Cert)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO alert_history (id, at, rule_id, rule_name, rule_kind, resource_id, app, node, severity, event, outcome, detail, silence_id, channel_id, error, cert_json, scope)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, fmtTime(e.At), e.RuleID, e.RuleName, e.RuleKind, e.ResourceID, e.App, e.Node, e.Severity,
		e.Event, e.Outcome, e.Detail, e.SilenceID, e.ChannelID, e.Error, certJSON, e.Scope)
	if err != nil {
		return fmt.Errorf("alerting: record history for rule %q: %w", e.RuleID, err)
	}
	if p := db.onHistoryItem.Load(); p != nil {
		(*p)(e.ID)
	}
	if p := db.onHistory.Load(); p != nil {
		(*p)()
	}
	return nil
}

// ResolveAllowed reports whether a resolved row may follow the rule's last fired or resolved row.
// A second resolved is never allowed, and a cert expiry resolve also needs a delivered firing before it.
func (db *DB) ResolveAllowed(ctx context.Context, ruleID, resourceID string, kind Kind) (bool, error) {
	var event, outcome string
	err := db.QueryRowContext(ctx, `
		SELECT event, outcome FROM alert_history
		WHERE rule_id = ? AND resource_id = ? AND event IN (?, ?)
		ORDER BY at DESC, rowid DESC LIMIT 1`, ruleID, resourceID, EventFired, EventResolved).Scan(&event, &outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return kind != KindCertExpiry, nil
	}
	if err != nil {
		return false, fmt.Errorf("alerting: read last lifecycle event for rule %q: %w", ruleID, err)
	}
	if event == EventResolved {
		return false, nil
	}
	return kind != KindCertExpiry || outcome == OutcomeSent, nil
}

// ListHistory returns entries newest first.
func (db *DB) ListHistory(ctx context.Context, f HistoryFilter) ([]HistoryEntry, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var (
		where []string
		args  []any
	)
	add := func(cond string, v any) {
		where = append(where, cond)
		args = append(args, v)
	}
	if f.App != "" {
		add("app = ?", f.App)
	}
	if f.Apps != nil {
		apps, err := json.Marshal(f.Apps)
		if err != nil {
			return nil, fmt.Errorf("alerting: encode history apps: %w", err)
		}
		add("app IN (SELECT value FROM json_each(?))", string(apps))
	}
	if f.RuleID != "" {
		add("rule_id = ?", f.RuleID)
	}
	if f.ChannelID != "" {
		add("channel_id = ?", f.ChannelID)
	}
	if f.Outcome != "" {
		add("outcome = ?", f.Outcome)
	}
	if f.Event != "" {
		add("event = ?", f.Event)
	}
	if !f.Since.IsZero() {
		add("at >= ?", fmtTime(f.Since))
	}
	if f.Before != nil {
		add("at < ?", fmtTime(*f.Before))
	}
	q := `SELECT id, at, rule_id, rule_name, rule_kind, resource_id, app, node, severity, event, outcome, detail, silence_id, channel_id, error, cert_json, scope FROM alert_history`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY at DESC, id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("alerting: list history: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []HistoryEntry
	for rows.Next() {
		var (
			e        HistoryEntry
			at       string
			certJSON string
		)
		if err := rows.Scan(&e.ID, &at, &e.RuleID, &e.RuleName, &e.RuleKind, &e.ResourceID, &e.App, &e.Node, &e.Severity,
			&e.Event, &e.Outcome, &e.Detail, &e.SilenceID, &e.ChannelID, &e.Error, &certJSON, &e.Scope); err != nil {
			return nil, fmt.Errorf("alerting: scan history row: %w", err)
		}
		e.Cert = decodeCertPayload(certJSON)
		if e.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("alerting: parse history time: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate history rows: %w", err)
	}
	return out, nil
}

// PruneHistory deletes entries older than cutoff and returns how many went.
func (db *DB) PruneHistory(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM alert_history WHERE at < ?`, fmtTime(cutoff))
	if err != nil {
		return 0, fmt.Errorf("alerting: prune history: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("alerting: prune history rows: %w", err)
	}
	return n, nil
}

func encodeCertPayload(c *CertPayload) (string, error) {
	if c == nil {
		return "", nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("alerting: encode cert payload: %w", err)
	}
	return string(b), nil
}

// decodeCertPayload tolerates empty or unreadable values so a bad row never hides the entry.
func decodeCertPayload(s string) *CertPayload {
	if s == "" {
		return nil
	}
	var c CertPayload
	if json.Unmarshal([]byte(s), &c) != nil || c.Domain == "" {
		return nil
	}
	return &c
}
