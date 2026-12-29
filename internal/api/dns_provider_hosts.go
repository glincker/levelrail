package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// fallbackResolver reads the provider choices once, for callers that derive hostnames in a loop.
func (rt *Router) fallbackResolver(ctx context.Context) ingress.FallbackResolver {
	return ingress.LoadFallbackResolver(ctx, rt.ingressSettings, rt.autoHostAddress(ctx))
}

// autoHost is the automatic hostname of one app under its effective DNS provider.
func (rt *Router) autoHost(ctx context.Context, app string) (string, bool) {
	return ingress.LoadAppFallbackResolver(ctx, rt.ingressSettings, rt.autoHostAddress(ctx), app).Domain(app)
}

const (
	settingAutoHostHistory = "auto_host_addresses"
	// maxAutoHostHistory bounds the kept addresses, the live one included.
	maxAutoHostHistory = 6
)

// autoHostState remembers the address automatic hostnames use, so a failed lookup never renames an
// app, and the recent ones, saved so an old URL keeps its route across restarts.
type autoHostState struct {
	mu      sync.Mutex
	live    string
	history []string // newest first
	loaded  bool
	saved   string
}

// autoHostConfigured reports a public host the operator set, which detection never replaces.
func (rt *Router) autoHostConfigured() bool {
	return rt.publicHost != "" && rt.publicHostSource != ingress.PublicHostSourceDetected
}

// savedAutoHost is the saved address when automatic hostnames can use it, else "". A local
// install has no public names, so its host stays fixed.
func (rt *Router) savedAutoHost(o store.ServerAddressOverride) string {
	if strings.EqualFold(rt.publicHost, ingress.LocalHost) {
		return ""
	}
	usable := func(ip string) bool {
		parsed := net.ParseIP(ip)
		return parsed != nil && ingress.IsPubliclyRoutable(parsed)
	}
	if usable(o.IPv4) {
		return o.IPv4
	}
	// Some DNS providers have no IPv6 names, so an IPv6 address never replaces a configured IPv4 one.
	if usable(o.IPv6) && splitFamilies([]string{rt.publicHost}).IPv4 == "" {
		return o.IPv6
	}
	return ""
}

// autoHostAddress is the address automatic hostnames are built from: the saved address, else the
// configured host, else the last detected one, else the one found at startup. It never probes: only
// the reconciler refreshes detection, so the API shows the names that are really routed.
func (rt *Router) autoHostAddress(ctx context.Context) string {
	configured := rt.autoHostConfigured()
	rt.autoHosts.mu.Lock()
	last := rt.autoHosts.live
	rt.autoHosts.mu.Unlock()
	if last == "" {
		last = rt.publicHost
	}
	var saved serverAddressPair
	if st := rt.serverAddressStore(); st != nil {
		o, err := st.GetServerAddressOverride(ctx)
		if err != nil {
			rt.logger.Warn("api: read server address override, automatic hostnames keep the last address", slog.String("error", err.Error()))
			return last
		}
		saved = serverAddressPair{IPv4: o.IPv4, IPv6: o.IPv6}
		if configured {
			if h := rt.savedAutoHost(o); h != "" {
				return h
			}
		}
	}
	if configured {
		return rt.publicHost
	}
	rt.autoDNS01.mu.Lock()
	detected := rt.autoDNS01.ip
	rt.autoDNS01.mu.Unlock()
	// IPv4 first: some providers have no IPv6 names. A private saved address builds no name, so it is skipped.
	startup := splitFamilies([]string{rt.publicHost})
	for _, ip := range []string{saved.IPv4, detected, startup.IPv4, saved.IPv6, startup.IPv6} {
		if _, err := netip.ParseAddr(ip); err == nil && ingress.IsPubliclyRoutable(net.ParseIP(ip)) {
			return ip
		}
	}
	return rt.publicHost
}

// AutoHostAddresses refreshes detection and returns the address for automatic hostnames plus the
// earlier ones whose names stay routed. The reconciler calls it once per pass.
func (rt *Router) AutoHostAddresses(ctx context.Context) (live string, previous []string) {
	// An unset source means nothing asked for detection.
	if rt.publicHostSource == ingress.PublicHostSourceDetected || rt.publicHostSource == ingress.PublicHostSourceNone {
		rt.autoDNS01PublicIPv4(ctx)
	}
	live = rt.autoHostAddress(ctx)
	s := &rt.autoHosts
	s.mu.Lock()
	s.live = live
	if !rt.autoHostConfigured() || live != rt.publicHost {
		rt.recordAutoHostLocked(ctx, live)
	}
	s.mu.Unlock()
	return live, rt.previousAutoHosts(ctx, live)
}

// recordAutoHostLocked moves live to the front of the history and saves it when it changed.
func (rt *Router) recordAutoHostLocked(ctx context.Context, live string) {
	s := &rt.autoHosts
	rt.loadAutoHostHistoryLocked(ctx)
	if ip := net.ParseIP(live); ip != nil && ingress.IsPubliclyRoutable(ip) {
		s.history = slices.DeleteFunc(s.history, func(h string) bool { return h == live })
		s.history = slices.Insert(s.history, 0, live)
		s.history = s.history[:min(len(s.history), maxAutoHostHistory)]
	}
	// An unread list is never overwritten, or one failed read would drop every old URL.
	if !s.loaded || rt.fixit.store == nil || len(s.history) == 0 {
		return
	}
	raw, err := json.Marshal(s.history)
	if err != nil || string(raw) == s.saved {
		return
	}
	if err := rt.fixit.store.SetFixitSetting(ctx, settingAutoHostHistory, string(raw), "system", time.Now()); err != nil {
		rt.logger.Warn("api: save earlier server addresses", slog.String("error", err.Error()))
		return
	}
	s.saved = string(raw)
}

// loadAutoHostHistoryLocked reads the saved list once; a failed read is tried again on the next call.
func (rt *Router) loadAutoHostHistoryLocked(ctx context.Context) {
	s := &rt.autoHosts
	if s.loaded || rt.fixit.store == nil {
		return
	}
	raw, _, err := rt.fixit.store.GetFixitSetting(ctx, settingAutoHostHistory)
	if err != nil {
		rt.logger.Warn("api: read earlier server addresses", slog.String("error", err.Error()))
		return
	}
	s.loaded, s.saved = true, raw
	var saved []string
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			rt.logger.Warn("api: decode earlier server addresses", slog.String("error", err.Error()))
		}
	}
	for _, h := range saved {
		ip := net.ParseIP(h)
		if len(s.history) < maxAutoHostHistory && ip != nil && ingress.IsPubliclyRoutable(ip) && !slices.Contains(s.history, h) {
			s.history = append(s.history, h)
		}
	}
}

// previousAutoHosts lists the startup address and the earlier ones, without live. A host the
// operator configured has none until a saved address replaces it.
func (rt *Router) previousAutoHosts(ctx context.Context, live string) []string {
	if rt.autoHostConfigured() && live == rt.publicHost {
		return nil
	}
	rt.autoHosts.mu.Lock()
	defer rt.autoHosts.mu.Unlock()
	rt.loadAutoHostHistoryLocked(ctx)
	var out []string
	for _, h := range append([]string{rt.publicHost}, rt.autoHosts.history...) {
		if h != "" && h != live && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// servedResolvers is the live resolver followed by those of the earlier addresses still routed.
func (rt *Router) servedResolvers(ctx context.Context) []ingress.FallbackResolver {
	live := rt.fallbackResolver(ctx)
	out := []ingress.FallbackResolver{live}
	for _, h := range rt.previousAutoHosts(ctx, rt.autoHostAddress(ctx)) {
		out = append(out, ingress.LoadFallbackResolver(ctx, rt.ingressSettings, h))
	}
	return out
}

// automaticHostOwner is the app serving domain under an automatic hostname, live or earlier, "" when none.
func automaticHostOwner(resolvers []ingress.FallbackResolver, services []store.DesiredService, domain string) string {
	for _, res := range resolvers {
		for _, svc := range services {
			if d, ok := res.Domain(svc.Name); ok && strings.EqualFold(d, domain) {
				return svc.Name
			}
		}
	}
	return ""
}
