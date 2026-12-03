package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/cloudflareips"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envIngressHoldWindow  = "APP_INGRESS_HOLD_WINDOW"
	defaultIngressHold    = 10 * time.Minute
	envIngressHardeningOn = "APP_INGRESS_HARDENING"

	envFallbackCertLifetime     = "APP_INGRESS_FALLBACK_CERT_LIFETIME"
	defaultFallbackCertLifetime = 6 * time.Hour
)

func ipHostingSettings(ctx context.Context, rs *runtimesettings.Service) ingressreconcile.IPHostingSettings {
	return ingressreconcile.IPHostingSettings{
		Mode:         rs.IPHosting(ctx),
		Profile:      rs.String(ctx, runtimesettings.KeyIngressIPCertProfile),
		LANAddresses: rs.List(ctx, runtimesettings.KeyIngressIPLANAddresses),
		RenewAlert:   rs.IPRenewAlert(ctx),
	}
}

// defaultAppSetting reads ingress.default_app live and clears a saved name whose app is gone.
func defaultAppSetting(settings func() *runtimesettings.Service, logger *slog.Logger) ingressreconcile.DefaultApp {
	return ingressreconcile.DefaultApp{
		Name: func(ctx context.Context) string { return settings().String(ctx, runtimesettings.KeyIngressDefaultApp) },
		Forget: func(ctx context.Context, name string) {
			rs := settings()
			if rs.Source(ctx, runtimesettings.KeyIngressDefaultApp) != runtimesettings.SourceSaved || rs.String(ctx, runtimesettings.KeyIngressDefaultApp) != name {
				return
			}
			if _, err := rs.Set(ctx, runtimesettings.KeyIngressDefaultApp, []byte(`""`), "system"); err != nil {
				logger.WarnContext(ctx, "ingress: could not clear the default app that no longer exists", slog.String("app", name), slog.String("error", err.Error()))
				return
			}
			logger.WarnContext(ctx, "ingress: cleared the default app because it no longer exists", slog.String("app", name))
		},
	}
}

// ingressEdge is the edge policy and hold tracker shared by every per-pass
// ingress controller.
type ingressEdge struct {
	hardening *ingressdriver.Hardening
	holds     *ingressdriver.HoldTracker
	inherited *ingressdriver.InheritedSockets
	// fallbackLifetime is how long a locally signed fallback certificate lives.
	fallbackLifetime time.Duration
}

// loadIngressEdge reads the APP_INGRESS_* tuning variables. Hardening is on by
// default; APP_INGRESS_HARDENING=false restores the bare Caddy config.
func loadIngressEdge(logger *slog.Logger, b *brand.Brand) (ingressEdge, error) {
	window := defaultIngressHold
	if raw := strings.TrimSpace(os.Getenv(envIngressHoldWindow)); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 0 {
			return ingressEdge{}, fmt.Errorf("%s=%q is not a non-negative duration", envIngressHoldWindow, raw)
		}
		window = d
	}
	edge := ingressEdge{holds: ingressdriver.NewHoldTracker(window), fallbackLifetime: defaultFallbackCertLifetime}
	if raw := strings.TrimSpace(os.Getenv(envFallbackCertLifetime)); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < time.Minute {
			return ingressEdge{}, fmt.Errorf("%s=%q is not a duration of at least 1m", envFallbackCertLifetime, raw)
		}
		edge.fallbackLifetime = d
	}
	inherited, err := ingressdriver.InheritSockets(os.Getenv, os.Getpid(), os.Getenv(ingressdriver.EnvSocketActivation))
	if err != nil {
		return ingressEdge{}, err
	}
	ingressdriver.ClearListenEnv()
	if inherited.Active() {
		logger.Info("ingress is using systemd socket activation: listeners survive control plane restarts",
			slog.Int("https_port", inherited.HTTPSPort), slog.Int("http_port", inherited.HTTPPort))
		edge.inherited = inherited
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv(envIngressHardeningOn)), "false") {
		logger.Warn("ingress hardening disabled by " + envIngressHardeningOn)
		return edge, nil
	}
	h, err := ingressdriver.HardeningFromEnv(os.Getenv)
	if err != nil {
		return ingressEdge{}, err
	}
	if inherited.Active() && strings.TrimSpace(os.Getenv(ingressdriver.EnvGracePeriod)) == "" {
		h.GracePeriod = 3 * time.Second
	}
	h.BrandName, h.DocsURL = b.Name, strings.TrimRight(b.DocsURL, "/")+"/domains-and-ingress"
	edge.hardening = &h
	return edge, nil
}

// edgeOverrideStore reads the dashboard-managed edge settings.
type edgeOverrideStore interface {
	GetIngressEdgeSettings(ctx context.Context) (store.IngressEdgeSettings, error)
}

// effectiveHardening layers the current dashboard settings over the boot
// policy each pass, so a saved change applies without a restart.
func (e ingressEdge) effectiveHardening(ctx context.Context, db edgeOverrideStore, logger *slog.Logger, rs *runtimesettings.Service) *ingressdriver.Hardening {
	h := e.layeredHardening(ctx, db, logger)
	if h != nil && rs != nil {
		h.MaxBodyBytes = ingressBodyCap(ctx, rs, h.MaxBodyBytes)
		h.BodyReadTimeout = time.Duration(rs.Limit(ctx, runtimesettings.KeyIngressBodyReadTimeoutSec)) * time.Second
		h.MaxConnsPerIP = rs.Limit(ctx, runtimesettings.KeyIngressMaxRequestsPerIP)
		h.UnmatchedMode = rs.String(ctx, runtimesettings.KeyIngressUnmatchedMode)
		h.UnmatchedRedirectURL = rs.String(ctx, runtimesettings.KeyIngressUnmatchedRedirectURL)
		h = withTrustedProxyPreset(h, rs.TrustedProxyPreset(ctx), cloudflareips.Default().CIDRs())
	}
	if h != nil {
		api.SetResolvedTrustedProxies(h.TrustedProxies)
	}
	return h
}

// withTrustedProxyPreset adds the preset's ranges, giving the one list the edge and the API both trust.
func withTrustedProxyPreset(h *ingressdriver.Hardening, preset string, cidrs []string) *ingressdriver.Hardening {
	if h == nil || preset != runtimesettings.TrustedProxyPresetCloudflare {
		return h
	}
	m := h.WithCloudflarePreset(cidrs)
	return &m
}

// ingressBodyCap lets the stored runtime setting win, and clamps every other source so no env value or override drops the cap below its floor.
func ingressBodyCap(ctx context.Context, rs *runtimesettings.Service, current int64) int64 {
	if rs.Source(ctx, runtimesettings.KeyIngressMaxBodyBytes) == runtimesettings.SourceSaved {
		return int64(rs.Limit(ctx, runtimesettings.KeyIngressMaxBodyBytes))
	}
	return int64(runtimesettings.ClampLimit(runtimesettings.KeyIngressMaxBodyBytes, int(current)))
}

func (e ingressEdge) layeredHardening(ctx context.Context, db edgeOverrideStore, logger *slog.Logger) *ingressdriver.Hardening {
	if e.hardening == nil {
		return nil
	}
	h := *e.hardening
	if db == nil {
		return &h
	}
	s, err := db.GetIngressEdgeSettings(ctx)
	if err != nil {
		logger.Warn("ingress edge settings unreadable, using the boot policy", slog.String("error", err.Error()))
		return &h
	}
	merged, err := h.WithOverrides(ingressdriver.EdgeOverrides{
		TrustedProxies: s.TrustedProxies, MaxHeaderBytes: s.MaxHeaderBytes, MaxBodyBytes: s.MaxBodyBytes,
		ReadHeaderTimeoutSecs: s.ReadHeaderTimeoutSecs, IdleTimeoutSecs: s.IdleTimeoutSecs,
	}, os.Getenv)
	if err != nil {
		logger.Warn("ingress edge settings invalid, using the boot policy", slog.String("error", err.Error()))
		return &h
	}
	return &merged
}

func (e ingressEdge) options(ctx context.Context, db edgeOverrideStore, logger *slog.Logger, rs *runtimesettings.Service) []ingressreconcile.Option {
	opts := []ingressreconcile.Option{ingressreconcile.WithHoldTracker(e.holds)}
	if rs != nil {
		opts = append(opts, ingressreconcile.WithHoldReasonGate(api.DiagnosticShowState(rs)))
	}
	if e.fallbackLifetime > 0 {
		opts = append(opts, ingressreconcile.WithFallbackCertLifetime(e.fallbackLifetime))
	}
	if e.inherited.Active() {
		opts = append(opts, ingressreconcile.WithInheritedSockets(e.inherited))
	}
	if h := e.effectiveHardening(ctx, db, logger, rs); h != nil {
		opts = append(opts, ingressreconcile.WithHardening(*h))
	}
	return opts
}

// liveMaxBodyBytes resolves the request body cap through the same layering the edge applies each pass.
func (e ingressEdge) liveMaxBodyBytes(db edgeOverrideStore, logger *slog.Logger, rs func() *runtimesettings.Service) func(context.Context) int64 {
	return func(ctx context.Context) int64 {
		h := e.effectiveHardening(ctx, db, logger, rs())
		if h == nil {
			return 0
		}
		return h.MaxBodyBytes
	}
}

// liveTrustedProxies resolves the list through the same layering as the edge
// (and publishes it to the API), so doctor never reports the env-only boot count.
func (e ingressEdge) liveTrustedProxies(db edgeOverrideStore, logger *slog.Logger, rs func() *runtimesettings.Service) func(context.Context) int {
	return func(ctx context.Context) int {
		if h := e.effectiveHardening(ctx, db, logger, rs()); h != nil {
			return len(h.TrustedProxies)
		}
		return 0
	}
}

func (e ingressEdge) doctorInfo() api.DoctorIngressEdge {
	info := api.DoctorIngressEdge{SocketActivation: e.inherited.Active(), Hardening: e.hardening != nil}
	if e.hardening != nil {
		info.TrustedProxies = len(e.hardening.TrustedProxies)
		info.MaxBodyBytes = e.hardening.MaxBodyBytes
		info.RetryWindow = e.hardening.RetryWindow
	}
	return info
}
