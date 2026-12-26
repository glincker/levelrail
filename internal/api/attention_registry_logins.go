package api

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
)

// registryLoginAttentionItems raises one row per typed-in registry login that
// expired or is inside the warning window the settings table already uses.
// Preset logins renew themselves and are skipped.
func (rt *Router) registryLoginAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: c11b5288b010
	if !hasAbility(abilities, AbilityRead) || rt.registryCredentials == nil {
		return nil
	}
	// Registry logins are instance wide, a team-only caller does not see them.
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: registry login visibility failed", slog.String("error", err.Error()))
		return nil
	}
	if !member {
		return nil
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list registry logins failed", slog.String("error", err.Error()))
		return nil
	}
	window := rt.certExpiryWarningWindow
	if window <= 0 {
		window = alerting.DefaultCertExpiryWarningWindow
	}
	var items []attention.Item
	for _, c := range creds {
		if c.Preset != "" || c.ExpiresAt == nil {
			continue
		}
		left := c.ExpiresAt.Sub(now)
		if left >= window {
			continue
		}
		at := c.ExpiresAt.UTC().Format(time.RFC3339)
		severity, days := attention.Warning, int(math.Ceil(left.Hours()/24))
		detail := "expires in " + strconv.Itoa(days) + " days (" + at + "), renew it so image pulls keep working"
		if days == 1 {
			detail = "expires within a day (" + at + "), renew it so image pulls keep working"
		}
		if left <= 0 {
			severity, days = attention.Critical, 0
			detail = "expired " + at + ", image pulls with it fail until it is renewed"
		}
		it := feedItem(severity, attention.KindRegistryLoginExpiry, c.Name, detail,
			map[string]string{"at": at, "days": strconv.Itoa(days), "host": c.RegistryHost})
		if left <= 0 {
			it.Title = "Registry login " + c.Name + " has expired"
		}
		items = append(items, it)
	}
	return items
}
