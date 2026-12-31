package alerting

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// DefaultAdminEmailChannelID is the notification channel the seeded rules are routed to when email is configured.
const DefaultAdminEmailChannelID = "chn_default_admin_email"

const defaultRouteSeedPrefix = "route-"

// RouteDefaultRules attaches every seeded rule that has no destination yet to an admin email channel, once per rule.
// Cert expiry rules are skipped: they default to the Inbox and email is opt-in per rule.
// An empty adminEmail (no email provider or no admin) leaves them in-app only, which the alert history and inbox always record.
// A rule is routed only once, so an operator who later detaches or changes its channel is never overridden.
func (db *DB) RouteDefaultRules(ctx context.Context, adminEmail string) (int, error) {
	if adminEmail == "" {
		return 0, nil
	}
	rules, err := db.ListDefaultRules(ctx)
	if err != nil {
		return 0, err
	}
	pending := make([]Rule, 0, len(rules))
	for _, r := range rules {
		if r.ChannelID != "" || r.NotifyURL != "" || r.Kind == KindCertExpiry {
			continue
		}
		var done int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_default_seeds WHERE key = ?`, defaultRouteSeedPrefix+r.ID).Scan(&done); err != nil {
			return 0, fmt.Errorf("alerting: read default route %q: %w", r.ID, err)
		}
		if done == 0 {
			pending = append(pending, r)
		}
	}
	if len(pending) == 0 {
		return 0, nil
	}
	if _, err := db.GetNotificationChannel(ctx, DefaultAdminEmailChannelID); errors.Is(err, ErrNotificationChannelNotFound) {
		if err := db.SaveNotificationChannel(ctx, NotificationChannel{ID: DefaultAdminEmailChannelID, Name: "Admin email", Kind: NotifyEmail, NotifyURL: adminEmail, Enabled: true}); err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	}
	var errs []error
	routed := 0
	for _, r := range pending {
		_, saved, err := db.editRule(ctx, r.ID, func(cur *Rule) bool {
			if cur.ChannelID != "" || cur.NotifyURL != "" {
				return false
			}
			cur.ChannelID, cur.NotifyKind = DefaultAdminEmailChannelID, NotifyEmail
			return true
		})
		if errors.Is(err, ErrRuleNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("alerting: route default rule %q: %w", r.ID, err))
			continue
		}
		if !saved {
			continue
		}
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, ?, ?)`,
			defaultRouteSeedPrefix+r.ID, r.ID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			errs = append(errs, fmt.Errorf("alerting: record default route %q: %w", r.ID, err))
			continue
		}
		routed++
	}
	return routed, errors.Join(errs...)
}

// CertExpiryEmail reports whether the default cert expiry rules currently route to the admin email channel.
func (db *DB) CertExpiryEmail(ctx context.Context) (bool, error) {
	rules, err := db.ListDefaultRules(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range rules {
		if r.Kind == KindCertExpiry && r.ChannelID == DefaultAdminEmailChannelID {
			return true, nil
		}
	}
	return false, nil
}

// SetCertExpiryEmail opts the default cert expiry rules in to (or out of) email at address. Other rules are untouched.
func (db *DB) SetCertExpiryEmail(ctx context.Context, address string, on bool) error {
	rules, err := db.ListDefaultRules(ctx)
	if err != nil {
		return err
	}
	if on {
		ch := NotificationChannel{ID: DefaultAdminEmailChannelID, Name: "Admin email", Kind: NotifyEmail, NotifyURL: address, Enabled: true}
		if err := db.SaveNotificationChannel(ctx, ch); err != nil {
			return fmt.Errorf("alerting: save admin email channel: %w", err)
		}
	}
	var errs []error
	for _, r := range rules {
		if r.Kind != KindCertExpiry {
			continue
		}
		_, _, err := db.editRule(ctx, r.ID, func(cur *Rule) bool {
			switch {
			case on:
				cur.ChannelID, cur.NotifyKind = DefaultAdminEmailChannelID, NotifyEmail
			case cur.ChannelID == DefaultAdminEmailChannelID:
				cur.ChannelID, cur.NotifyKind, cur.NotifyURL = "", "", ""
			default:
				return false
			}
			cur.Enabled = cur.OwnEnabled
			return true
		})
		if err != nil && !errors.Is(err, ErrRuleNotFound) {
			errs = append(errs, fmt.Errorf("alerting: set cert expiry email on %q: %w", r.ID, err))
		}
	}
	return errors.Join(errs...)
}
