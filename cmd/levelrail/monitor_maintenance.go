package main

import (
	"context"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

type monitorHostStore interface {
	ListActiveDomainMaintenance(ctx context.Context, now time.Time) ([]store.DomainMaintenance, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListAllServiceEnvironmentDomains(ctx context.Context) (map[string]map[string][]string, error)
}

// monitorMaintenance holds back a down monitor whose target is in planned maintenance.
// Every failed read leaves the alert on.
type monitorMaintenance struct {
	Hosts   monitorHostStore
	Alerts  incidentAlertSource
	Monitor func(ctx context.Context, id string) (monitor.Monitor, error)
	Logger  *slog.Logger
}

func monitorHost(m monitor.Monitor) string {
	// ref: 8848d90e7d74
	host := m.Spec.Host
	if m.Kind == monitor.KindHTTP || m.Kind == monitor.KindAPI || m.Kind == monitor.KindWebSocket {
		u, err := url.Parse(m.Spec.URL)
		if err != nil {
			return ""
		}
		host = u.Hostname()
	}
	return strings.ToLower(host)
}

// Held reports why monitor id is quiet right now.
func (h *monitorMaintenance) Held(ctx context.Context, id string, now time.Time) (string, bool) {
	if h == nil || h.Monitor == nil {
		return "", false
	}
	m, err := h.Monitor(ctx, id)
	if err != nil {
		h.warn("read monitor", err)
		return "", false
	}
	host := monitorHost(m)
	if host == "" {
		return "", false
	}
	active, err := h.Hosts.ListActiveDomainMaintenance(ctx, now)
	if err != nil {
		h.warn("list domain maintenance", err)
	}
	for _, d := range active {
		if strings.EqualFold(d.Domain, host) {
			return "domain maintenance on " + host, true
		}
	}
	return h.appMuted(ctx, host, now)
}

// appMuted asks whether the app serving host has its probe alerts muted.
func (h *monitorMaintenance) appMuted(ctx context.Context, host string, now time.Time) (string, bool) {
	if h.Alerts == nil {
		return "", false
	}
	svcs, err := h.Hosts.ListDesiredServices(ctx)
	if err != nil {
		h.warn("list apps", err)
		return "", false
	}
	sets, err := h.Hosts.ListAllServiceEnvironmentDomains(ctx)
	if err != nil {
		h.warn("list environment domains", err)
		return "", false
	}
	silences, err := h.Alerts.ListActiveSilences(ctx, now)
	if err != nil {
		h.warn("list silences", err)
	}
	windows, err := h.Alerts.ListMaintenanceWindows(ctx)
	if err != nil {
		h.warn("list maintenance windows", err)
	}
	for i := range svcs {
		s := &svcs[i]
		domains := store.EffectiveServiceDomains(s.Domains, s.EnvironmentID, sets[s.Name])
		if !slices.ContainsFunc(domains, func(d string) bool { return strings.EqualFold(d, host) }) {
			continue
		}
		ac := alerting.AlertContext{Kind: string(alerting.KindAppUnhealthy), App: s.Name}
		if hit, ok := alerting.FindMute(silences, windows, ac, now); ok {
			return hit.Detail, true
		}
	}
	return "", false
}

func (h *monitorMaintenance) warn(what string, err error) {
	log := h.Logger
	if log == nil {
		log = slog.Default()
	}
	log.Warn("monitor maintenance: "+what+" failed", slog.String("error", err.Error()))
}

// heldMonitorDowns filters at read time, so a monitor still down afterwards alerts.
type heldMonitorDowns struct {
	ctx  context.Context
	src  alerting.MonitorDownSource
	hold *monitorMaintenance
}

// MonitorsDown returns the downs that are not held.
func (d heldMonitorDowns) MonitorsDown() []alerting.MonitorDown {
	now := time.Now()
	return slices.DeleteFunc(d.src.MonitorsDown(), func(m alerting.MonitorDown) bool {
		_, held := d.hold.Held(d.ctx, m.MonitorID, now)
		return held
	})
}
