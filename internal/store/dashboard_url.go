package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

// previousDashboardHostsKey holds, comma separated, dashboard hosts that still answer after the primary domain moved.
const previousDashboardHostsKey = "previous_dashboard_hosts"

func splitDashboardHosts(raw, primary string) []string {
	var out []string
	for h := range strings.SplitSeq(raw, ",") {
		if h != "" && !strings.EqualFold(h, primary) {
			out = append(out, h)
		}
	}
	return out
}

// PreviousDashboardHosts lists the hosts the dashboard moved away from that nobody has confirmed leaving yet.
func (db *DB) PreviousDashboardHosts(ctx context.Context) ([]string, error) {
	raw, _, err := db.GetFixitSetting(ctx, previousDashboardHostsKey)
	if err != nil || raw == "" {
		return nil, err
	}
	s, err := db.GetIngressSettings(ctx)
	if err != nil {
		return nil, err
	}
	return splitDashboardHosts(raw, s.PrimaryDomain), nil
}

// RetirePreviousDashboardHosts stops serving the previous hosts, unless the primary domain moved away from primary meanwhile.
func (db *DB) RetirePreviousDashboardHosts(ctx context.Context, primary string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM fixit_settings WHERE key = ?
		AND EXISTS (SELECT 1 FROM ingress_settings WHERE id = 1 AND lower(primary_domain) = lower(?))`,
		previousDashboardHostsKey, primary)
	if err != nil {
		return fmt.Errorf("store: retire previous dashboard hosts: %w", err)
	}
	return nil
}

// keepPreviousDashboardHost remembers the current primary domain before next replaces it.
// Clearing the domain is a request to stop serving, so it forgets them all.
func (db *DB) keepPreviousDashboardHost(ctx context.Context, next string) error {
	cur, err := db.GetIngressSettings(ctx)
	if err != nil {
		return err
	}
	if strings.EqualFold(cur.PrimaryDomain, next) {
		return nil
	}
	raw, _, err := db.GetFixitSetting(ctx, previousDashboardHostsKey)
	if err != nil {
		return err
	}
	var hosts []string
	if next != "" {
		hosts = splitDashboardHosts(raw, next)
		old := strings.ToLower(cur.PrimaryDomain)
		if old != "" && !slices.Contains(hosts, old) {
			hosts = append(hosts, old)
		}
	}
	if len(hosts) == 0 && raw == "" {
		return nil
	}
	return db.SetFixitSetting(ctx, previousDashboardHostsKey, strings.Join(hosts, ","), "system", time.Now())
}

// GetDashboardURL returns the configured public dashboard URL, or "" when unset.
func (db *DB) GetDashboardURL(ctx context.Context) (string, error) {
	var u sql.NullString
	err := db.reader().QueryRowContext(ctx, `SELECT dashboard_url FROM ingress_settings WHERE id = 1`).Scan(&u)
	if err != nil {
		return "", fmt.Errorf("store: get dashboard url: %w", err)
	}
	return u.String, nil
}

// SetDashboardURL stores the public dashboard URL; "" clears it.
func (db *DB) SetDashboardURL(ctx context.Context, u string) error {
	_, err := db.ExecContext(ctx, `UPDATE ingress_settings SET dashboard_url = ? WHERE id = 1`,
		sql.NullString{String: u, Valid: u != ""})
	if err != nil {
		return fmt.Errorf("store: set dashboard url: %w", err)
	}
	return nil
}
