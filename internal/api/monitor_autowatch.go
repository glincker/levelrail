package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tlsowner"
)

const (
	auditActionMonitorAutoWatch = "monitor.auto_watch"
	// monitorAutoWatchSeenKey is internal state kept beside the settings, not a registered setting.
	monitorAutoWatchSeenKey = "monitors.auto_watch_seen"

	// The same defaults "monitors cover" uses.
	autoWatchInterval = time.Minute
	autoWatchTimeout  = 5 * time.Second
)

// MonitorAutoWatchState stores which domains the sweep has already dealt with.
type MonitorAutoWatchState interface {
	ListRuntimeSettings(ctx context.Context) ([]store.RuntimeSettingRow, error)
	SetRuntimeSetting(ctx context.Context, key, value, actor string, now time.Time) error
	DeleteRuntimeSetting(ctx context.Context, key string) error
}

type autoWatchSeen struct {
	Domains []string `json:"domains"`
	// Limited records that the monitor limit was already logged.
	Limited bool `json:"limited,omitempty"`
}

type autoWatchVerdict int

const (
	autoWatchCreate autoWatchVerdict = iota
	// autoWatchLater is a domain that is not ready yet and is looked at again.
	autoWatchLater
	autoWatchNever
)

// RunMonitorAutoWatch watches new domains until ctx ends.
func (rt *Router) RunMonitorAutoWatch(ctx context.Context, every time.Duration, state MonitorAutoWatchState) {
	// ref: 06859de3f1d1
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := rt.sweepMonitorAutoWatch(ctx, state, rt.autoWatchRows); err != nil {
				rt.logger.Warn("api: monitor auto watch skipped", slog.String("error", err.Error()))
			}
		}
	}
}

// autoWatchRows are the app domains with the same annotations GET /api/v1/domains shows.
func (rt *Router) autoWatchRows(ctx context.Context) ([]domainResource, error) {
	domains, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, err
	}
	maintenance, err := rt.domainMaintenance.ListDomainMaintenance(ctx)
	if err != nil {
		return nil, err
	}
	auth, err := rt.domainBasicAuth.ListDomainBasicAuth(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]domainResource, 0, len(domains))
	for _, d := range domains {
		rows = append(rows, domainResource{
			Domain: d.Domain, ServiceName: d.ServiceName, Kind: domainKindApp,
			MaintenanceEnabled: slices.Contains(maintenance, d.Domain),
			HasBasicAuth:       slices.ContainsFunc(auth, func(a store.DomainBasicAuth) bool { return a.Domain == d.Domain }),
			ACMEFailure:        acmeFailureFor(d.Domain),
		})
	}
	// An error stops the sweep, so a preview is never watched by accident.
	if err := rt.markPreviewDomains(ctx, rows); err != nil {
		return nil, err
	}
	rt.annotateDomainTLS(ctx, rows)
	rt.annotateDomainReachability(ctx, rows)
	rt.annotateDomainIssues(ctx, rows)
	rt.annotateDomainEnvAndExpiry(ctx, rows)
	rt.annotateDomainFallback(ctx, rows)
	return rows, nil
}

// autoWatchJudge keeps a monitor from starting out red: anything not yet serving waits.
func autoWatchJudge(d domainResource) autoWatchVerdict {
	switch {
	case d.Preview || d.Automatic || strings.Contains(d.Domain, "*") || d.HasBasicAuth || d.TLSOwner == string(tlsowner.Internal):
		return autoWatchNever
	case d.MaintenanceEnabled || len(d.Issues) > 0 || d.ReachableURL == "":
		return autoWatchLater
	case d.TLSOwner == string(tlsowner.ACME) && (d.TLSDaysLeft == nil || d.Fallback || d.ACMEFailure != nil):
		return autoWatchLater
	}
	return autoWatchCreate
}

// autoWatchKey is scheme, host and port, so a hand-made monitor on any path counts.
func autoWatchKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	if port == "" {
		port = "443"
		if scheme == "http" {
			port = "80"
		}
	}
	return scheme + "://" + strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) + ":" + port
}

func loadAutoWatchSeen(ctx context.Context, state MonitorAutoWatchState) (*autoWatchSeen, error) {
	rows, err := state.ListRuntimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Key != monitorAutoWatchSeenKey {
			continue
		}
		var seen autoWatchSeen
		if err := json.Unmarshal([]byte(r.Value), &seen); err != nil {
			return nil, err
		}
		return &seen, nil
	}
	return nil, nil
}

func saveAutoWatchSeen(ctx context.Context, state MonitorAutoWatchState, seen autoWatchSeen) error {
	raw, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	return state.SetRuntimeSetting(ctx, monitorAutoWatchSeenKey, string(raw), "monitor-auto-watch", time.Now())
}

// sweepMonitorAutoWatch adds monitors for domains first seen after the switch went on.
// Every domain is remembered, so a deleted monitor is never recreated.
func (rt *Router) sweepMonitorAutoWatch(ctx context.Context, state MonitorAutoWatchState, list func(context.Context) ([]domainResource, error)) error {
	if rt.runtimeSettings == nil {
		return nil
	}
	seen, err := loadAutoWatchSeen(ctx, state)
	if err != nil {
		return err
	}
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyMonitorsAutoWatch) {
		if seen == nil {
			return nil
		}
		// Forgetting on switch off makes the next switch on start from what exists then.
		return state.DeleteRuntimeSetting(ctx, monitorAutoWatchSeenKey)
	}
	if seen == nil {
		domains, err := rt.domains.ListServiceDomains(ctx)
		if err != nil {
			return err
		}
		base := autoWatchSeen{Domains: []string{}}
		for _, d := range domains {
			base.Domains = append(base.Domains, strings.ToLower(d.Domain))
		}
		return saveAutoWatchSeen(ctx, state, base)
	}
	svc := rt.monitorSvc()
	if svc == nil {
		return nil
	}
	rows, err := list(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(seen.Domains))
	for _, d := range seen.Domains {
		known[d] = true
	}
	rows = slices.DeleteFunc(rows, func(d domainResource) bool { return known[strings.ToLower(d.Domain)] })
	if len(rows) == 0 {
		return nil
	}
	monitors, err := svc.List(ctx)
	if err != nil {
		return err
	}
	covered := map[string]bool{}
	for _, m := range monitors {
		if m.Kind == monitor.KindHTTP {
			covered[autoWatchKey(m.Spec.URL)] = true
		}
	}
	changed := false
	for _, d := range rows {
		verdict := autoWatchJudge(d)
		if key := autoWatchKey(d.ReachableURL); key != "" && covered[key] {
			verdict = autoWatchNever
		}
		if verdict == autoWatchLater {
			continue
		}
		if verdict == autoWatchCreate {
			created, err := svc.Create(ctx, monitor.CreateInput{Monitor: monitor.Monitor{
				Name: d.Domain[:min(len(d.Domain), 120)], Kind: monitor.KindHTTP, Enabled: true,
				Interval: autoWatchInterval, Timeout: autoWatchTimeout, Spec: monitor.Spec{URL: d.ReachableURL},
			}})
			switch {
			case errors.Is(err, monitor.ErrLimit):
				if !seen.Limited {
					rt.logger.Warn("api: monitor auto watch stopped at the monitor limit", slog.String("domain", d.Domain), slog.String("error", err.Error()))
					seen.Limited, changed = true, true
				}
				if changed {
					return saveAutoWatchSeen(ctx, state, *seen)
				}
				return nil
			case errors.Is(err, monitor.ErrInvalid):
				rt.logger.Warn("api: monitor auto watch refused", slog.String("domain", d.Domain), slog.String("error", err.Error()))
			case err != nil:
				rt.logger.Warn("api: monitor auto watch failed", slog.String("domain", d.Domain), slog.String("error", err.Error()))
				continue
			default:
				seen.Limited = false
				covered[autoWatchKey(d.ReachableURL)] = true
				rt.auditAutoWatch(ctx, d.Domain, d.ServiceName, created.ID)
			}
		}
		seen.Domains = append(seen.Domains, strings.ToLower(d.Domain))
		changed = true
	}
	if !changed {
		return nil
	}
	return saveAutoWatchSeen(ctx, state, *seen)
}

func (rt *Router) auditAutoWatch(ctx context.Context, domain, app, monitorID string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	detail, _ := json.Marshal(map[string]string{"domain": domain, "app": app, "monitor_id": monitorID})
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "monitor-auto-watch", ActorName: "monitor auto watch",
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/monitors", StatusCode: http.StatusCreated,
		ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionMonitorAutoWatch, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: monitor auto watch audit failed", slog.String("error", err.Error()))
	}
}
