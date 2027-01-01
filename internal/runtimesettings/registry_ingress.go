package runtimesettings

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Registered keys for the ingress body cap and the in-memory access log window.
const (
	KeyIngressMaxBodyBytes  = "ingress.max_body_bytes"
	KeyAccessLogRetention   = "telemetry.access_log_retention"
	KeyIngressFallbackCerts = "ingress.fallback_certs"
	// KeyIngressIssueForWildcardDNSHosts lets a new app's sslip.io style host order a certificate at creation.
	KeyIngressIssueForWildcardDNSHosts = "ingress.issue_for_wildcard_dns_hosts"
	// KeyVisitorSaltRotation sets how often the salt behind visitor hashes changes.
	KeyVisitorSaltRotation = "telemetry.visitor_salt_rotation"
	// KeyVisitorHistoryRetention sets how long hourly visitor rollups are kept; 0 turns persistence off.
	KeyVisitorHistoryRetention = "telemetry.visitor_history_retention"
	// KeyVisitorSessionTimeout is the idle gap that ends one estimated visit.
	KeyVisitorSessionTimeout = "telemetry.visitor_session_timeout"
	// KeyVisitorBotPatterns lets an operator add User-Agent substrings that count as bots.
	KeyVisitorBotPatterns = "telemetry.visitor_bot_patterns"
	// KeyIngressTLSMinVersion and KeyIngressTLSCipherProfile set the TLS floor and cipher list of the ingress.
	KeyIngressTLSMinVersion    = "ingress.tls_min_version"
	KeyIngressTLSCipherProfile = "ingress.tls_cipher_profile"
	// Keys for how often, and how long, automatic DNS-01 detection asks the network.
	KeyIngressAutoDNS01NATTTL        = "ingress.auto_dns01_nat_ttl"
	KeyIngressAutoDNS01ZoneTTL       = "ingress.auto_dns01_zone_ttl"
	KeyIngressAutoDNS01Retry         = "ingress.auto_dns01_retry"
	KeyIngressAutoDNS01LookupTimeout = "ingress.auto_dns01_lookup_timeout"
	// Keys for the name server lookups that choose between several DNS providers.
	KeyIngressAutoDNS01DelegationTTL    = "ingress.auto_dns01_delegation_ttl"
	KeyIngressAutoDNS01DelegationRetry  = "ingress.auto_dns01_delegation_retry"
	KeyIngressAutoDNS01DelegationBudget = "ingress.auto_dns01_delegation_budget"
	// KeyIngressForwarderTestsPerMin caps one caller's "test this target" requests.
	KeyIngressForwarderTestsPerMin = "ingress.forwarder_tests_per_minute"
	// FallbackCertsEager and FallbackCertsLazy are the accepted ingress.fallback_certs values.
	FallbackCertsEager         = "eager"
	FallbackCertsLazy          = "lazy"
	ingressBodyCeiling         = 10 << 30
	ingressBodyDefault         = 1 << 30
	minAccessLogRetention      = time.Hour
	maxAccessLogRetention      = 365 * 24 * time.Hour
	defaultAccessLogRetention  = maxAccessLogRetention
	minVisitorSaltRotation     = time.Hour
	maxVisitorSaltRotation     = 30 * 24 * time.Hour
	defaultVisitorSaltRotation = 24 * time.Hour
	minVisitorSession          = time.Minute
	maxVisitorSession          = 24 * time.Hour
	defaultVisitorSession      = 30 * time.Minute
	maxBotPatterns             = 200
	minBotPattern              = 3
	maxBotPatternLen           = 64
	maxVisitorHistory          = 90 * 24 * time.Hour
	defaultVisitorHistory      = 7 * 24 * time.Hour
)

func init() {
	registerLimit(Definition{
		Key: KeyIngressForwarderTestsPerMin, Category: CategoryNetworking, Default: "20", Apply: ApplyLive,
		Title:       "Forwarder target tests per minute",
		Description: "How many external forwarder targets one user or token may test per minute, each test being one outbound request. From 1 to 600.",
	}, 1, 600)
	Register(Definition{
		Key: KeyIngressAutoDNS01NATTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "10m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Automatic DNS-01: public address reuse",
		Description: "How long the detected public address is reused when deciding whether this server is behind NAT, from 1m to 24h. A server address you set yourself applies at once.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01ZoneTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "10m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Automatic DNS-01: zone list reuse",
		Description: "How long the DNS provider's zone list is reused when deciding whether a domain can use DNS-01, from 1m to 24h. A zone added at the provider is noticed after this time.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01Retry, Category: CategoryNetworking, Kind: KindDuration, Default: "1m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Automatic DNS-01: retry delay",
		Description: "How long to wait after a failed public address or zone lookup before asking again, from 10s to 1h. The last good answer stands meanwhile.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01LookupTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "3s",
		Apply: ApplyLive, CheckValue: durationRangeCheck(500*time.Millisecond, 30*time.Second),
		Title:       "Automatic DNS-01: lookup timeout",
		Description: "Longest one public address or zone lookup may hold up an ingress update, from 500ms to 30s. Raise it when the DNS provider account holds many zones.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01DelegationTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "10m",
		Env: "APP_DNS01_DELEGATION_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Automatic DNS-01: name server reuse",
		Description: "With several DNS providers connected, how long the name servers found for a domain are reused when choosing the provider, from 1m to 24h.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01DelegationRetry, Category: CategoryNetworking, Kind: KindDuration, Default: "1m",
		Env: "APP_DNS01_DELEGATION_RETRY", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Automatic DNS-01: name server retry delay",
		Description: "How long to wait after a failed name server lookup before asking again, from 10s to 1h. The last good answer stands meanwhile.",
	})
	Register(Definition{
		Key: KeyIngressAutoDNS01DelegationBudget, Category: CategoryNetworking, Kind: KindDuration, Default: "2s",
		Env: "APP_DNS01_DELEGATION_BUDGET", Apply: ApplyLive, CheckValue: durationRangeCheck(500*time.Millisecond, 30*time.Second),
		Title:       "Automatic DNS-01: name server lookup budget",
		Description: "Longest all name server lookups together may hold up one ingress update, from 500ms to 30s.",
	})
	Register(Definition{
		Key: KeyIngressTLSMinVersion, Category: CategoryNetworking, Kind: KindString, Default: "1.2",
		Env: "APP_INGRESS_TLS_MIN_VERSION", Apply: ApplyLive, AllowedStrings: []string{"1.2", "1.3"},
		Title:       "Ingress minimum TLS version",
		Description: "Lowest TLS version the ingress accepts, 1.2 or 1.3; TLS 1.0 and 1.1 are never allowed. 1.3 turns away older clients. A saved change re-renders the ingress config at once, with no restart.",
	})
	Register(Definition{
		Key: KeyIngressTLSCipherProfile, Category: CategoryNetworking, Kind: KindString, Default: "modern",
		Env: "APP_INGRESS_TLS_CIPHER_PROFILE", Apply: ApplyLive, AllowedStrings: []string{"modern", "compatible"},
		Title:       "Ingress cipher profile",
		Description: "modern keeps the built-in TLS 1.2 suites (ECDHE with AES-GCM or ChaCha20). compatible adds the wider ECDHE CBC suites for old clients and has no effect with a TLS 1.3 minimum. A saved change re-renders the ingress config at once, with no restart.",
	})
	registerLimit(Definition{
		Key: KeyIngressMaxBodyBytes, Category: CategoryNetworking, Default: strconv.Itoa(ingressBodyDefault), Env: "APP_INGRESS_MAX_BODY_BYTES", Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "Ingress request body limit",
		Description: "Largest request body in bytes the ingress accepts for each route before answering HTTP 413, from 1 MiB to 10 GiB. A saved change re-renders the ingress config at once, with no restart; a per-app override still applies. An environment value below the minimum is raised to it and 0 no longer disables the cap.",
	}, bodyLimitFloor, ingressBodyCeiling)
	Register(Definition{
		Key: KeyIngressFallbackCerts, Category: CategoryNetworking, Kind: KindString, Default: FallbackCertsEager,
		Env: "APP_INGRESS_FALLBACK_CERTS", Apply: ApplyLive, AllowedStrings: []string{FallbackCertsEager, FallbackCertsLazy},
		Title:       "Fallback domain certificates",
		Description: "When an app has no domain and gets an automatic sslip.io style hostname, eager orders its certificate as soon as the route exists (today's behavior) and lazy orders it on the first TLS request for that hostname. Lazy keeps a burst of new apps from spending certificate rate limits on hosts nobody opens. A saved change re-renders the ingress config at once, with no restart; domains you configured yourself are always eager.",
	})
	Register(Definition{
		Key: KeyIngressIssueForWildcardDNSHosts, Category: CategoryNetworking, Kind: KindBool, Default: "false",
		Env: "APP_INGRESS_ISSUE_FOR_WILDCARD_DNS_HOSTS", Apply: ApplyLive,
		Title:       "Issue certificates for wildcard DNS hosts at creation",
		Description: "When off, creating an app never orders a public certificate for its automatic sslip.io or nip.io style hostname; the order waits for the first TLS request to that host. When on, the order follows the fallback domain certificates mode. A saved change re-renders the ingress config at once, with no restart.",
	})
	Register(Definition{
		Key: KeyAccessLogRetention, Category: CategoryObservability, Kind: KindDuration, Default: defaultAccessLogRetention.String(),
		Env: "APP_ACCESS_LOG_RETENTION", Apply: ApplyLive, CheckValue: durationRangeCheck(minAccessLogRetention, maxAccessLogRetention),
		Title:       "Access log retention",
		Description: "How long the recent-requests view keeps a request, from 1h to 8760h; the ring still holds only the latest entries per route. The next read uses a changed value. An environment value of 0 now means the maximum.",
	})
	Register(Definition{
		Key: KeyVisitorSaltRotation, Category: CategoryObservability, Kind: KindDuration, Default: defaultVisitorSaltRotation.String(),
		Env: "APP_VISITOR_SALT_ROTATION", Apply: ApplyLive, CheckValue: durationRangeCheck(minVisitorSaltRotation, maxVisitorSaltRotation),
		Title:       "Visitor hash salt rotation",
		Description: "How often the salt used to hash client addresses for the visitor counts changes, from 1h to 720h. Addresses are never stored; the same person is counted once per salt period, so a shorter period is more private and counts a returning visitor more than once. The next read uses a changed value.",
	})
	Register(Definition{
		Key: KeyVisitorHistoryRetention, Category: CategoryObservability, Kind: KindDuration, Default: defaultVisitorHistory.String(),
		Env: "APP_VISITOR_HISTORY_RETENTION", Apply: ApplyLive, CheckValue: visitorHistoryCheck,
		Title:       "Visitor history retention",
		Description: "How long hourly visitor rollups (requests, status classes, unique visitors per salt period, a few top pages and referrers) are kept per app and domain so the 7d and 30d visitor windows survive a restart, from 1h to 2160h; 0 keeps nothing beyond the in-memory log. No client address is ever stored. A saved change applies at the next flush and 0 removes the stored rollups.",
	})
	Register(Definition{
		Key: KeyVisitorSessionTimeout, Category: CategoryObservability, Kind: KindDuration, Default: defaultVisitorSession.String(),
		Env: "APP_VISITOR_SESSION_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(minVisitorSession, maxVisitorSession),
		Title:       "Visitor session timeout",
		Description: "How long a visitor can stay idle before their next page view counts as a new visit, from 1m to 24h. Visits are an estimate derived from page views per privacy period, not tracked sessions. The next flush and read use a changed value.",
	})
	Register(Definition{
		Key: KeyVisitorBotPatterns, Category: CategoryObservability, Kind: KindStringList, Default: "",
		Env: "APP_VISITOR_BOT_PATTERNS", Apply: ApplyLive, CheckItem: botPatternCheck, CheckValue: botPatternListCheck,
		Title:       "Extra bot patterns",
		Description: "Extra User-Agent substrings, case-insensitive, that the traffic classifier counts as bots on top of the built-in list, 3 to 64 printable characters each and at most 200 entries. Nothing is downloaded: you supply the list. Give a JSON array to include a colon. A saved change reaches the classifier within a minute.",
	})
}

// botPatternCheck accepts a short printable ASCII substring.
func botPatternCheck(item string) error {
	if len(item) < minBotPattern || len(item) > maxBotPatternLen {
		return fmt.Errorf("pattern %q must be %d to %d characters", item, minBotPattern, maxBotPatternLen)
	}
	if strings.HasPrefix(item, "#") || item != strings.TrimSpace(item) {
		return fmt.Errorf("pattern %q must not start with # or have edge spaces", item)
	}
	for _, r := range item {
		if r < 0x20 || r > 0x7e {
			return fmt.Errorf("pattern %q must use printable ASCII only", item)
		}
	}
	return nil
}

func botPatternListCheck(canonical string) error {
	if n := len(listOf(canonical)); n > maxBotPatterns {
		return fmt.Errorf("at most %d patterns are allowed, got %d", maxBotPatterns, n)
	}
	return nil
}

// VisitorSessionTimeout returns the session gap forced into its range.
func (s *Service) VisitorSessionTimeout(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeyVisitorSessionTimeout)
	switch {
	case d < minVisitorSession:
		return defaultVisitorSession
	case d > maxVisitorSession:
		return maxVisitorSession
	}
	return d
}

// VisitorBotPatterns returns the operator-supplied bot patterns.
func (s *Service) VisitorBotPatterns(ctx context.Context) []string {
	return s.List(ctx, KeyVisitorBotPatterns)
}

// visitorHistoryCheck allows 0 (off) or a duration inside the supported range.
func visitorHistoryCheck(canonical string) error {
	d, err := time.ParseDuration(canonical)
	if err != nil || d < 0 || (d > 0 && d < minAccessLogRetention) || d > maxVisitorHistory {
		return fmt.Errorf("value must be 0 (off) or a duration between %s and %s", minAccessLogRetention, maxVisitorHistory)
	}
	return nil
}

// VisitorHistoryRetention returns the rollup window forced into its range; 0 means persistence is off.
func (s *Service) VisitorHistoryRetention(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeyVisitorHistoryRetention)
	switch {
	case d <= 0:
		return 0
	case d < minAccessLogRetention:
		return minAccessLogRetention
	case d > maxVisitorHistory:
		return maxVisitorHistory
	}
	return d
}

// VisitorSaltRotation returns the salt period forced into its range.
func (s *Service) VisitorSaltRotation(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeyVisitorSaltRotation)
	switch {
	case d < minVisitorSaltRotation:
		return defaultVisitorSaltRotation
	case d > maxVisitorSaltRotation:
		return maxVisitorSaltRotation
	}
	return d
}

// AccessLogRetention returns the access log window forced into its range, so a stray env seed can never hide every record.
func (s *Service) AccessLogRetention(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeyAccessLogRetention)
	switch {
	case d <= 0:
		return defaultAccessLogRetention
	case d < minAccessLogRetention:
		return minAccessLogRetention
	case d > maxAccessLogRetention:
		return maxAccessLogRetention
	}
	return d
}
