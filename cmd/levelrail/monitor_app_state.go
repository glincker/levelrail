package main

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

type monitorAppStore interface {
	DomainAppOwnerOf(ctx context.Context, domain string) (string, bool, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
}

// monitorAppState tells the monitor engine which targets are down on purpose.
// Every failed read probes, so a store error never silences a monitor.
type monitorAppState struct {
	Apps   monitorAppStore
	Logger *slog.Logger
}

// Skip is a monitor.SkipFunc. DNS and ping answer whether or not the app runs, so they stay on.
func (a monitorAppState) Skip(ctx context.Context, m monitor.Monitor) string {
	// ref: 0eed041d2205
	switch m.Kind {
	case monitor.KindHTTP, monitor.KindAPI, monitor.KindTCP, monitor.KindTLS, monitor.KindWebSocket:
	default:
		return ""
	}
	host := strings.TrimSuffix(monitorHost(m), ".")
	if host == "" {
		return ""
	}
	app, found, err := a.Apps.DomainAppOwnerOf(ctx, host)
	if err != nil {
		return a.probeAnyway(m.ID, err)
	}
	if !found {
		return ""
	}
	// Sleep is read first: a sleeping app is also suspended.
	sleep, err := a.Apps.GetAppSleep(ctx, app)
	if err != nil {
		return a.probeAnyway(m.ID, err)
	}
	if sleep.Sleeping {
		return monitor.StateAppAsleep
	}
	svc, err := a.Apps.GetDesiredService(ctx, app)
	if err != nil {
		return a.probeAnyway(m.ID, err)
	}
	if svc != nil && svc.Suspended {
		return monitor.StateAppStopped
	}
	return ""
}

func (a monitorAppState) probeAnyway(id string, err error) string {
	a.Logger.Warn("monitor app state lookup failed, probing", slog.String("monitor", id), slog.String("error", err.Error()))
	return ""
}
