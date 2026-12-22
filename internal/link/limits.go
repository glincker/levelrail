package link

import (
	"strconv"
	"strings"
	"time"
)

// Environment names that seed the link limits.
const (
	EnvInviteTTL         = "APP_LINK_INVITE_TTL"
	EnvRequestsPerMinute = "APP_LINK_REQUESTS_PER_MINUTE"
	EnvRequestTTL        = "APP_LINK_DEPLOY_REQUEST_TTL"
	EnvCloseTimeout      = "APP_LINK_CLOSE_TIMEOUT"
	EnvStartWait         = "APP_LINK_START_WAIT"
	EnvRevokeNoticeTTL   = "APP_LINK_REVOKE_NOTICE_TTL"
	EnvStateMaxBytes     = "LEVELRAIL_CORE_LINK_STATE_MAX_BYTES"
	EnvRefusalAudits     = "APP_LINK_REFUSAL_AUDITS_PER_MINUTE"
)

// maxInviteTTL caps how long an invitation can live, whatever the setting says.
const maxInviteTTL = 15 * time.Minute

// maxRevokeNoticeTTL caps how long a revoked link can keep its keys.
const maxRevokeNoticeTTL = 30 * 24 * time.Hour

// Limits bounds what a link can do and how long pairing may take.
type Limits struct {
	InviteTTL         time.Duration
	RequestsPerMinute int
	// RequestTTL is the furthest expiry a peer may put on a request.
	RequestTTL   time.Duration
	CloseTimeout time.Duration
	// StartWait bounds how long a new pairing waits for the link process.
	StartWait time.Duration
	// RevokeNoticeTTL is how long a revoked link keeps its keys, only to tell a peer that is away.
	RevokeNoticeTTL time.Duration
	StateMaxBytes   int
	// RefusalAudits is how many refused connections of one link are audited per minute.
	RefusalAudits int
}

// LoadLimits reads the seeds from getenv; invalid values fall back to the defaults.
func LoadLimits(getenv func(string) string) Limits {
	return Limits{
		InviteTTL:         min(durationSeed(getenv, EnvInviteTTL, 10*time.Minute), maxInviteTTL),
		RequestsPerMinute: intSeed(getenv, EnvRequestsPerMinute, 60),
		RequestTTL:        durationSeed(getenv, EnvRequestTTL, 2*time.Minute),
		CloseTimeout:      durationSeed(getenv, EnvCloseTimeout, 5*time.Second),
		StartWait:         durationSeed(getenv, EnvStartWait, 10*time.Second),
		RevokeNoticeTTL:   min(durationSeed(getenv, EnvRevokeNoticeTTL, 7*24*time.Hour), maxRevokeNoticeTTL),
		StateMaxBytes:     intSeed(getenv, EnvStateMaxBytes, 64<<10),
		RefusalAudits:     intSeed(getenv, EnvRefusalAudits, 1),
	}
}

func durationSeed(getenv func(string) string, name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(getenv(name))); err == nil && d > 0 {
		return d
	}
	return def
}

func intSeed(getenv func(string) string, name string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(getenv(name))); err == nil && n > 0 {
		return n
	}
	return def
}
