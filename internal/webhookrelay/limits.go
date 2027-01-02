package webhookrelay

import (
	"strconv"
	"strings"
	"time"
)

// Environment names of the relay limits. Unset, invalid or non positive values keep the default.
const (
	EnvMaxBodyBytes   = "LEVELRAIL_WEBHOOK_RELAY_MAX_BODY_BYTES"
	EnvMaxHeaderBytes = "LEVELRAIL_WEBHOOK_RELAY_MAX_HEADER_BYTES"
	EnvMaxEntries     = "LEVELRAIL_WEBHOOK_RELAY_MAX_ENTRIES"
	EnvMaxTotalBytes  = "LEVELRAIL_WEBHOOK_RELAY_MAX_TOTAL_BYTES"
	EnvMaxHooks       = "LEVELRAIL_WEBHOOK_RELAY_MAX_HOOKS"
	EnvMaxOwnerHooks  = "LEVELRAIL_WEBHOOK_RELAY_MAX_HOOKS_PER_OWNER"
	EnvMaxConcurrent  = "LEVELRAIL_WEBHOOK_RELAY_MAX_CONCURRENT"
	EnvRetention      = "LEVELRAIL_WEBHOOK_RELAY_RETENTION"
	EnvHookTTL        = "LEVELRAIL_WEBHOOK_RELAY_URL_TTL"
	EnvMaxPollWait    = "LEVELRAIL_WEBHOOK_RELAY_MAX_POLL_WAIT"
)

// Limits caps what the public intake can make the server hold.
type Limits struct {
	MaxBodyBytes   int64
	MaxHeaderBytes int64         // header names and values, plus path and query
	MaxEntries     int           // per URL, the oldest is dropped first
	MaxTotalBytes  int64         // across all URLs, new requests are refused past it
	MaxHooks       int           // live URLs
	MaxOwnerHooks  int           // live URLs per owner
	MaxConcurrent  int           // intake requests being read at once
	Retention      time.Duration // age at which a held request is dropped
	HookTTL        time.Duration // longest life of a URL
	MaxPollWait    time.Duration
}

// DefaultLimits are the limits used when nothing is configured.
func DefaultLimits() Limits {
	// ref: 2867a12145a6
	return Limits{
		MaxBodyBytes:   1 << 20,
		MaxHeaderBytes: 32 << 10,
		MaxEntries:     50,
		MaxTotalBytes:  64 << 20,
		MaxHooks:       50,
		MaxOwnerHooks:  5,
		MaxConcurrent:  16,
		Retention:      time.Hour,
		HookTTL:        24 * time.Hour,
		MaxPollWait:    25 * time.Second,
	}
}

// LimitsFromEnv overlays the configured values on the defaults.
func LimitsFromEnv(getenv func(string) string) Limits {
	l := DefaultLimits()
	num := func(key string, dst *int64) {
		if n, err := strconv.ParseInt(strings.TrimSpace(getenv(key)), 10, 64); err == nil && n > 0 {
			*dst = n
		}
	}
	count := func(key string, dst *int) {
		if n, err := strconv.Atoi(strings.TrimSpace(getenv(key))); err == nil && n > 0 {
			*dst = n
		}
	}
	dur := func(key string, dst *time.Duration) {
		if d, err := time.ParseDuration(strings.TrimSpace(getenv(key))); err == nil && d > 0 {
			*dst = d
		}
	}
	num(EnvMaxBodyBytes, &l.MaxBodyBytes)
	num(EnvMaxHeaderBytes, &l.MaxHeaderBytes)
	num(EnvMaxTotalBytes, &l.MaxTotalBytes)
	count(EnvMaxEntries, &l.MaxEntries)
	count(EnvMaxHooks, &l.MaxHooks)
	count(EnvMaxOwnerHooks, &l.MaxOwnerHooks)
	count(EnvMaxConcurrent, &l.MaxConcurrent)
	dur(EnvRetention, &l.Retention)
	dur(EnvHookTTL, &l.HookTTL)
	dur(EnvMaxPollWait, &l.MaxPollWait)
	return l
}
