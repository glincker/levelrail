package api

import (
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/errorcause"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

const attentionErrorSeverity = "warning"

// errorCauseAttentionItems is one item per shared cause or bad deploy, and one
// per app for returned errors no cause explains.
func (rt *Router) errorCauseAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: be5170f7c428
	st, ok := rt.errTrack.store.(fleetErrorStore)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	since := rt.errorFleetSince(r.Context(), now)
	// Reused far longer than the page's cache, so polling the inbox does not regroup.
	list, issues, err := rt.errorCauses(r, st, errorFleetQuery{status: telemetry.ErrorStatusOpen, since: since},
		rt.errorFleetSeconds(r.Context(), runtimesettings.KeyErrorsCauseAttentionSeconds))
	if err != nil {
		rt.logger.Warn("api: attention feed: error causes failed", slog.String("error", err.Error()))
		return nil
	}
	isNew := func(it errorFleetItem) bool { return it.FirstSeenNs >= since.UnixNano() }
	grouped := map[string]bool{}
	var out []attention.Item
	add := func(kind, subject, detail string, count int) {
		out = append(out, feedItem(attentionErrorSeverity, kind, subject, detail,
			map[string]string{"count": strconv.Itoa(count), "name": subject}))
	}
	for _, c := range list.Causes {
		fresh := slices.ContainsFunc(c.Issues, func(it errorFleetItem) bool { return isNew(it) || it.Regressed })
		var kind string
		switch {
		case !fresh:
			continue
		case c.Kind == errorcause.KindDeploy && c.latestDeploy:
			kind = attention.KindErrorsAfterDeploy
		case c.Kind == errorcause.KindDeploy:
			continue
		default:
			kind = attention.KindErrorsSharedCause
		}
		subject := c.Subject
		if subject == "" {
			subject = c.Apps[0]
		}
		for _, it := range c.Issues {
			grouped[it.App+"/"+it.Fingerprint] = true
		}
		add(kind, subject, c.Reason, len(c.Issues))
	}
	returned := map[string]int{}
	for _, it := range issues {
		if it.Regressed && !grouped[it.App+"/"+it.Fingerprint] {
			returned[it.App]++
		}
	}
	apps := make([]string, 0, len(returned))
	for app := range returned {
		apps = append(apps, app)
	}
	slices.Sort(apps)
	for _, app := range apps {
		add(attention.KindErrorsReturned, app, "Errors that were resolved are happening again.", returned[app])
	}
	return out
}
