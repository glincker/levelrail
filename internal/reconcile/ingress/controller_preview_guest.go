package ingress

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// PreviewGuestStore is optional on ServiceStore: preview hosts with a live guest link.
type PreviewGuestStore interface {
	ListPreviewGuestHosts(ctx context.Context, now time.Time) ([]string, error)
}

// previewGuestGates maps each password protected preview host with a live guest link to its link
// check. Any failure returns none, which leaves the normal sign-in in place.
func (c *Controller) previewGuestGates(ctx context.Context) map[string]*ingress.AuthGate {
	gs, ok := c.store.(PreviewGuestStore)
	if !ok {
		return nil
	}
	hosts, err := gs.ListPreviewGuestHosts(ctx, time.Now())
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: preview guest links not applied", slog.String("error", err.Error()))
		return nil
	}
	rows := make([]store.DomainAuthGate, 0, len(hosts))
	for _, h := range hosts {
		rows = append(rows, store.DomainAuthGate{Domain: h, Enabled: true, Provider: store.GateProviderBuiltin})
	}
	if len(rows) == 0 {
		return nil
	}
	gates := authGatesByDomain(ctx, c.logger, rows, os.Getenv, builtinGate{dial: c.dashboardDial, secret: c.gateSecret})
	for _, g := range gates {
		if g != nil {
			g.SetHeaders[ingress.GateHeaderMode] = ingress.GateModePreviewGuest
		}
	}
	return gates
}

// attachPreviewGuests touches single host routes behind a password only, so a link never opens a sibling host.
func attachPreviewGuests(routes []ingress.ProxyRoute, wake []ingress.WakeRoute, gates map[string]*ingress.AuthGate) {
	if len(gates) == 0 {
		return
	}
	for i := range routes {
		if r := &routes[i]; len(r.Hosts) == 1 && r.BasicAuth != nil {
			r.PreviewGuest = gates[r.Hosts[0]]
		}
	}
	for i := range wake {
		if r := &wake[i]; len(r.Hosts) == 1 && r.BasicAuth != nil {
			r.PreviewGuest = gates[r.Hosts[0]]
		}
	}
}
