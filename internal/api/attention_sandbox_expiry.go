package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// roughWait says how long d is in the largest unit that still reads precisely.
func roughWait(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

// sandboxExpiryAttentionItems names each sandbox the caller may see that expires within the warning window.
func (rt *Router) sandboxExpiryAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 3b8f02d6a9c1
	st := rt.sandboxes()
	if st == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	warn := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesExpiryWarnSeconds)) * time.Second
	if warn <= 0 {
		return nil
	}
	all, err := st.ListSandboxes(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list sandboxes failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range all {
		left := time.Unix(s.ExpiresAt, 0).Sub(now)
		if left <= 0 || left > warn || !rt.sandboxVisible(r, s) {
			continue
		}
		extend := min(rt.runtimeSettings.Int(ctx, runtimesettings.KeySandboxesDefaultTTLSeconds), rt.sandboxMaxTTL(ctx))
		it := feedItem(attention.Warning, attention.KindSandboxExpiring, s.ID,
			"It is removed with its data when it expires. Extend it to keep working.",
			map[string]string{"name": s.Name, "at": time.Unix(s.ExpiresAt, 0).UTC().Format(time.RFC3339), "extend_seconds": strconv.Itoa(extend)})
		it.Title = "Sandbox " + s.Name + " expires in " + roughWait(left)
		items = append(items, it)
	}
	return items
}
