package api

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const eventCloudflareDrift = "cloudflare.drift"

// driftKindInventory maps the alert kinds to the inventory kinds they count.
var driftKindInventory = map[string]string{
	"dns":    cloudflarehub.KindDNSRecords,
	"tunnel": cloudflarehub.KindTunnels,
	"access": cloudflarehub.KindAccessApps,
}

type driftAlertConfig struct {
	Enabled       bool
	MinTotal      int
	CriticalKinds []string
	Cooldown      time.Duration
}

type driftAlert struct {
	Total    int
	ByKind   map[string]int
	Severity string
}

// driftAlertFor decides the event: critical for a listed kind, warning at the threshold, none otherwise.
func driftAlertFor(cfg driftAlertConfig, byKind map[string]int) (driftAlert, bool) {
	// ref: f600a4f258fc
	if !cfg.Enabled {
		return driftAlert{}, false
	}
	total, critical := 0, false
	for k, n := range byKind {
		total += n
		if n > 0 && slices.Contains(cfg.CriticalKinds, k) {
			critical = true
		}
	}
	if total == 0 {
		return driftAlert{}, false
	}
	switch {
	case critical:
		return driftAlert{Total: total, ByKind: byKind, Severity: "critical"}, true
	case total >= cfg.MinTotal:
		return driftAlert{Total: total, ByKind: byKind, Severity: "warning"}, true
	}
	return driftAlert{}, false
}

// driftCooldown keeps the last emitted counts in memory; a restart may repeat one event, which is fine.
type driftCooldown struct {
	mu     sync.Mutex
	at     time.Time
	total  int
	byKind map[string]int
}

// allow reports whether the alert may go out, and records it when it does.
func (c *driftCooldown) allow(a driftAlert, cooldown time.Duration, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	same := c.byKind != nil && c.total == a.Total && maps.Equal(c.byKind, a.ByKind)
	if same && now.Sub(c.at) < cooldown {
		return false
	}
	c.at, c.total, c.byKind = now, a.Total, maps.Clone(a.ByKind)
	return true
}

// One hub per instance, so one tracker serves the whole control plane.
var cloudflareDriftCooldown = &driftCooldown{}

// reset forgets the last emit so the next drift after a clean sync is raised at once.
func (c *driftCooldown) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byKind = nil
}

func (rt *Router) driftAlertConfig(ctx context.Context) driftAlertConfig {
	s := rt.runtimeSettings
	return driftAlertConfig{
		Enabled:       s.Bool(ctx, runtimesettings.KeyCloudflareDriftAlertEnabled),
		MinTotal:      s.Int(ctx, runtimesettings.KeyCloudflareDriftAlertMinTotal),
		CriticalKinds: s.List(ctx, runtimesettings.KeyCloudflareDriftAlertCriticalKinds),
		Cooldown:      time.Duration(s.Int(ctx, runtimesettings.KeyCloudflareDriftAlertCooldownMins)) * time.Minute,
	}
}

// emitCloudflareDriftAlert runs after a hub sync and raises at most one event, with counts only.
func (rt *Router) emitCloudflareDriftAlert(ctx context.Context) {
	if rt.runtimeSettings == nil || rt.eventWebhooks == nil || rt.cloudflareInventory == nil {
		return
	}
	cfg := rt.driftAlertConfig(ctx)
	if !cfg.Enabled {
		return
	}
	byKind := make(map[string]int, len(driftKindInventory))
	for k, inv := range driftKindInventory {
		_, total, err := rt.cloudflareInventory.ListHubInventory(ctx, cloudflareScope(), store.HubInventoryFilter{Kind: inv, Drift: store.HubDriftOpen, Limit: 1})
		if err != nil {
			return
		}
		byKind[k] = total
	}
	a, ok := driftAlertFor(cfg, byKind)
	if !ok {
		cloudflareDriftCooldown.reset()
		return
	}
	if !cloudflareDriftCooldown.allow(a, cfg.Cooldown, time.Now()) {
		return
	}
	rt.eventWebhooks.Emit(eventhook.Event{Type: eventCloudflareDrift, Data: map[string]any{
		"total": a.Total, "by_kind": a.ByKind, "severity": a.Severity,
	}})
}
