package alerting

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/changes"
)

// alertLinks derives the logs (for the firing window) and nearest deploy links from the app's alerts page link.
func alertLinks(alertsLink string, res changes.Result) (logs, deploy string) {
	base, ok := strings.CutSuffix(alertsLink, "/alerts")
	if !ok || base == "" {
		return "", ""
	}
	q := url.Values{"tab": {"search"}}
	if !res.Since.IsZero() && !res.Until.IsZero() {
		q.Set("from", res.Since.UTC().Format(time.RFC3339))
		q.Set("to", res.Until.UTC().Format(time.RFC3339))
	}
	logs = base + "/logs?" + q.Encode()
	for _, c := range res.Changes {
		if c.Kind == changes.KindDeploy || c.Kind == changes.KindRollback {
			deploy = base + "/deploys"
			break
		}
	}
	return logs, deploy
}

// elapsedDuration renders d with at most two units, such as 12m or 2h5m.
func elapsedDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
	return fmt.Sprintf("%dd%dh", int(d/(24*time.Hour)), int(d%(24*time.Hour)/time.Hour))
}

// linksSuffix adds the "jump to" lines to a message.
func linksSuffix(ev Event) string {
	if ev.Resolved {
		if ev.AlertsLink == "" {
			return ""
		}
		return "\nAlerts: " + ev.AlertsLink
	}
	if ev.LogsLink == "" {
		return ev.MuteLine
	}
	out := "\nLogs for this window: " + ev.LogsLink
	if ev.DeployLink != "" {
		out += "\nNearest deploy: " + ev.DeployLink
	}
	return out + ev.MuteLine
}
