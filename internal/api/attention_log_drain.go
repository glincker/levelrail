package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const kindLogDrainFailing = "log_drain_failing"

const (
	drainStateNoData  = "no_data"
	drainStateOK      = "ok"
	drainStateFailing = "failing"
)

// logDrainHealthReader is satisfied by *telemetry.DrainForwarder.
type logDrainHealthReader interface {
	Health(resourceID string) (telemetry.DrainHealth, bool)
}

// SetLogDrainHealth gives drain reads and the attention feed their delivery record. Call before serving.
func (rt *Router) SetLogDrainHealth(h logDrainHealthReader) { rt.logDrainHealth = h }

// logDrainDelivery is what happened to an app's logs since the drain last started.
type logDrainDelivery struct {
	State         string     `json:"state"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt   *time.Time `json:"last_error_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	Failures      int        `json:"failures,omitempty"`
	DroppedLines  int64      `json:"dropped_lines,omitempty"`
	// Fix is the command that corrects the drain, set only while it is failing.
	Fix string `json:"fix,omitempty"`
}

func (rt *Router) logDrainDelivery(app string, d store.LogDrain) *logDrainDelivery {
	// ref: 1aa1e67a00ef
	if rt.logDrainHealth == nil || !d.Enabled {
		return nil
	}
	h, _ := rt.logDrainHealth.Health(logBudgetResourcePrefix + app)
	out := &logDrainDelivery{State: drainStateNoData, LastError: h.LastError, Failures: h.Failures, DroppedLines: h.DroppedLines}
	if !h.LastSuccessAt.IsZero() {
		out.State, out.LastSuccessAt = drainStateOK, &h.LastSuccessAt
	}
	if !h.LastErrorAt.IsZero() {
		out.LastErrorAt = &h.LastErrorAt
	}
	if h.Failures > 0 {
		out.State, out.Fix = drainStateFailing, rt.logDrainFixCommand(app, d)
	}
	return out
}

// logDrainFixCommand names the flag that holds this sink's credential, or the target when it has none.
func (rt *Router) logDrainFixCommand(app string, d store.LogDrain) string {
	flags := "--target <url>"
	switch {
	case usesDrainToken(d.Type):
		flags = "--token-file <file>"
	case d.HeaderName != "":
		flags = "--header-name " + attention.ShellArg(d.HeaderName) + " --header-value-file <file>"
	}
	return rt.cliName() + " apps log-drain set " + attention.ShellArg(app) + " " + flags
}

// logDrainAttentionItems warns for each visible app whose logs are not reaching their drain.
func (rt *Router) logDrainAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.logDrainHealth == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: log drain visibility failed", slog.String("error", err.Error()))
		return nil
	}
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	after := rt.logDrainFailingAfter(r.Context())
	var items []attention.Item
	for _, svc := range services {
		if svc.LogDrain == nil || !svc.LogDrain.Enabled || !canSee(svc.Name) {
			continue
		}
		h, ok := rt.logDrainHealth.Health(logBudgetResourcePrefix + svc.Name)
		if !ok || !h.Failing(after) {
			continue
		}
		detail := fmt.Sprintf("Logs are not reaching the drain because %s; %d lines dropped.", h.LastError, h.DroppedLines)
		it := feedItem(attention.Warning, kindLogDrainFailing, svc.Name, detail, map[string]string{"app": svc.Name})
		it.Title = "Log drain of " + svc.Name + " is failing"
		it.Action = "Open the app's Integrations tab to correct the drain, or run: " + rt.logDrainFixCommand(svc.Name, *svc.LogDrain)
		it.Link = "/apps/" + url.PathEscape(svc.Name) + "/integrations"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

func (rt *Router) logDrainFailingAfter(ctx context.Context) int {
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyLogDrainFailingAfter)
}
