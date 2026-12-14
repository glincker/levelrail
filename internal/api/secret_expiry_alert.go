package api

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

// ExpiringSecrets satisfies alerting.SecretExpirySource: secrets inside the warning window.
func (rt *Router) ExpiringSecrets(ctx context.Context, now time.Time) ([]alerting.ExpiringSecret, int, error) {
	// ref: b83f06a1c4d9
	st, ok := rt.apps.(secretExpiryStore)
	if !ok {
		return nil, 0, nil
	}
	days := rt.secretExpiryWarnDays(ctx)
	rows, err := st.ListExpiringSecrets(ctx, now.Add(time.Duration(days)*secretExpiryDay), secretExpiryMaxLimit)
	if err != nil {
		return nil, days, fmt.Errorf("api: list expiring secrets for alerts: %w", err)
	}
	out := make([]alerting.ExpiringSecret, len(rows))
	for i, s := range rows {
		out[i] = alerting.ExpiringSecret{App: s.App, Key: s.Key, ExpiresAt: s.ExpiresAt, WarnedDays: s.WarnedDays}
	}
	return out, days, nil
}

// MarkSecretExpiryWarned records the tier just alerted so it does not fire again.
func (rt *Router) MarkSecretExpiryWarned(ctx context.Context, app, key string, days int) error {
	st, ok := rt.apps.(secretExpiryStore)
	if !ok {
		return nil
	}
	return st.MarkSecretExpiryWarned(ctx, app, key, days)
}
