package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/certfallback"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/cloudflareips"
	"github.com/glincker/levelrail/internal/ingress"
	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
)

// setupDNS01Check lets the settings API refuse enabling DNS-01 for every host while no provider is connected.
func (s *bootState) setupDNS01Check() {
	db, sec := s.db, s.secretsManager
	s.ingressDriver.SetCARetryBackoff(func(c context.Context) (time.Duration, time.Duration) {
		rs := s.apiRouter.RuntimeSettings()
		return rs.Duration(c, runtimesettings.KeyIngressCARetryBase), rs.Duration(c, runtimesettings.KeyIngressCARetryMax)
	})
	s.startCloudflareIPsRefresh()
	s.startCertFallbackRetry()
	if sec == nil {
		s.apiRouter.SetDNS01ProviderCheck(func(context.Context) bool { return false })
		return
	}
	opts := []ingressreconcile.Option{
		ingressreconcile.WithCloudflareDNSTokens(sec),
		ingressreconcile.WithRoute53DNSCredentials(sec),
		ingressreconcile.WithGoogleCloudDNSKey(sec),
		ingressreconcile.WithDNSTokens(sec),
		ingressreconcile.WithHubDNSToken(hubDNSToken(s.cloudflareHub)),
		ingressreconcile.WithHubDNSTokenFor(hubDNSTokenFor(s.cloudflareHub)),
		ingressreconcile.WithAutoDNS01(nil, s.apiRouter.AutoDNS01Zone),
		delegationLimitsOption(s.apiRouter.RuntimeSettings),
	}
	s.apiRouter.SetDNS01ProviderCheck(func(ctx context.Context) bool {
		return ingressreconcile.DNSProviderConnected(ctx, db, opts...)
	})
	s.apiRouter.SetDNS01HostCheck(func(ctx context.Context, host string) bool {
		return ingressreconcile.DNS01Covers(ctx, db, host, opts...)
	})
}

// delegationLimitsOption reads the stored name server lookup limits on each use.
func delegationLimitsOption(settings func() *runtimesettings.Service) ingressreconcile.Option {
	return ingressreconcile.WithDelegationLimits(func(ctx context.Context) ingressreconcile.DelegationLimits {
		rs := settings()
		if rs == nil {
			return ingressreconcile.DelegationLimits{}
		}
		return ingressreconcile.DelegationLimits{
			TTL:    rs.Duration(ctx, runtimesettings.KeyIngressAutoDNS01DelegationTTL),
			Retry:  rs.Duration(ctx, runtimesettings.KeyIngressAutoDNS01DelegationRetry),
			Budget: rs.Duration(ctx, runtimesettings.KeyIngressAutoDNS01DelegationBudget),
		}
	})
}

// newCloudflareHub builds the Cloudflare service the API and DNS-01 share; nil without a master key.
func (s *bootState) newCloudflareHub() *cloudflarehub.Service {
	if s.secretsManager == nil {
		return nil
	}
	return cloudflarehub.New(s.db, s.secretsManager, nil).WithSecretNotFound(secrets.ErrValueNotFound).
		WithZonesTTL(func(c context.Context) time.Duration {
			return s.apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyCloudflareAccountZonesTTL)
		}).
		WithZonesRetry(func(c context.Context) time.Duration {
			return s.apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyCloudflareAccountZonesRetry)
		})
}

// hubDNSToken says whether any connected Cloudflare account may edit DNS; hubDNSTokenFor names the one per host.
func hubDNSToken(hub *cloudflarehub.Service) func(context.Context) (string, error) {
	if hub == nil {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		accounts, err := hub.AccountsWith(ctx, cloudflarehub.FeatureDNS)
		if err != nil || len(accounts) == 0 {
			return "", err
		}
		return accounts[0].Token, nil
	}
}

func hubDNSTokenFor(hub *cloudflarehub.Service) func(context.Context, string) (string, error) {
	if hub == nil {
		return nil
	}
	return func(ctx context.Context, host string) (string, error) {
		return hub.TokenForZone(ctx, cloudflarehub.FeatureDNS, host)
	}
}

// startCloudflareIPsRefresh keeps the Cloudflare range list current; every knob is re-read from stored settings each round.
func (s *bootState) startCloudflareIPsRefresh() {
	rs := s.apiRouter.RuntimeSettings()
	limits := func(c context.Context) cloudflareips.Limits {
		return cloudflareips.Limits{
			Timeout:   rs.Duration(c, runtimesettings.KeyCloudflareIPsTimeout),
			MaxBytes:  int64(rs.Int(c, runtimesettings.KeyCloudflareIPsMaxBytes)),
			MinRanges: rs.Int(c, runtimesettings.KeyCloudflareIPsMinRanges),
		}
	}
	next := func(c context.Context) time.Duration { return rs.Duration(c, runtimesettings.KeyCloudflareIPsRefresh) }
	go cloudflareips.Default().Run(s.ctx, limits, next, s.engine.Nudge)
}

// startCertFallbackRetry re-requests a public certificate for domains stuck on the local fallback once their DNS points here.
func (s *bootState) startCertFallbackRetry() {
	rs, router := s.apiRouter.RuntimeSettings(), s.apiRouter
	r := &certfallback.Retrier{
		Store:      s.db,
		Candidates: router.CertFallbackCandidates,
		Resolves: func(c context.Context, domain string) bool {
			return certfallback.ResolvesHere(c, domain, ingress.DetectPublicIPs(c))
		},
		Interval: func(c context.Context) time.Duration {
			return rs.Duration(c, runtimesettings.KeyCertFallbackRetryInterval)
		},
		MaxRetries: func(c context.Context) int { return rs.Int(c, runtimesettings.KeyCertFallbackRetryMax) },
		Audit: func(c context.Context, domain, detail string) {
			router.AuditCertFallbackDrop(c, "system", "cert-fallback", "fallback certificate retry", domain, detail)
		},
		Nudge: s.engine.Nudge,
		Evict: s.ingressDriver.ResetCertCache,
	}
	go r.Run(s.ctx)
}
