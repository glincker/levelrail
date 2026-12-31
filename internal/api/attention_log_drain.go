package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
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

// missedLogsItem warns about lines a recovered drain never received. Holes live in memory only.
func (rt *Router) missedLogsItem(ctx context.Context, app string) (attention.Item, bool) {
	v, ok := logDrainResenders.Load(rt)
	if !ok {
		return attention.Item{}, false
	}
	resender, ok := v.(*telemetry.DrainResender)
	if !ok {
		return attention.Item{}, false
	}
	dest, err := resender.Destination(ctx, app)
	if errors.Is(err, telemetry.ErrResendNoDrain) {
		return attention.Item{}, false
	}
	if err != nil {
		rt.logger.Warn("api: attention feed: log drain destination failed", slog.String("app", app), slog.String("error", err.Error()))
		return attention.Item{}, false
	}
	cutoff := time.Now().Add(-rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogsRetention))
	gaps := resender.Gaps(app, dest.Incarnation, cutoff)
	it, missed := missedLogsRow(app, gaps)
	if missed && rt.missedLogsGone(ctx, resender, app, gaps) {
		return attention.Item{}, false
	}
	return it, missed
}

// missedLogsGone is true only when none of the missed range is stored any more, so nothing can be
// sent again. A failed lookup says the lines may still be there.
func (rt *Router) missedLogsGone(ctx context.Context, resender *telemetry.DrainResender, app string, gaps []telemetry.DrainGap) bool {
	window, err := rt.logResendWindow(ctx, app)
	if err != nil {
		if !errors.Is(err, errLogResendNoAge) {
			rt.logger.Warn("api: attention feed: log resend window failed", slog.String("app", app), slog.String("error", err.Error()))
		}
		return false
	}
	spans := make([]telemetry.LogSpan, 0, len(gaps))
	for _, g := range gaps {
		spans = append(spans, telemetry.LogSpan{From: g.From, To: g.To})
	}
	for _, span := range clipLogSpans(spans, window.floor, time.Now()) {
		n, _, _, err := resender.Count(ctx, app, span)
		if err != nil {
			rt.logger.Warn("api: attention feed: count missed logs failed", slog.String("app", app), slog.String("error", err.Error()))
			return false
		}
		if n > 0 {
			return false
		}
	}
	return true
}

func missedLogsRow(app string, gaps []telemetry.DrainGap) (attention.Item, bool) {
	var lines int64
	for _, g := range gaps {
		lines += g.Lines
	}
	if lines <= 0 {
		return attention.Item{}, false
	}
	it := feedItem(attention.Warning, attention.KindLogDrainMissed, app, "The drain works again, these lines were not sent to it.", map[string]string{"app": app, "lines": strconv.FormatInt(lines, 10)})
	it.Title = fmt.Sprintf("%d lines of %s never reached the drain", lines, app)
	it.Action = "Send the stored lines again, some may arrive twice"
	it.Link = "/apps/" + url.PathEscape(app) + "/integrations"
	return it, true
}

// logDrainAttentionItems warns for each visible app whose logs are not reaching their drain, or missed some.
func (rt *Router) logDrainAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.logDrainHealth == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: log drain visibility failed", slog.String("error", err.Error()))
		return nil
	}
	services, err := rt.serviceFeedHeads(r.Context())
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
			if it, missed := rt.missedLogsItem(r.Context(), svc.Name); missed {
				items = append(items, it)
			}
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
