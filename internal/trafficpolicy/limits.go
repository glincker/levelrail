package trafficpolicy

import (
	"os"
	"strconv"
	"time"
)

// Environment variables that tune the caps below. Every one is optional.
const (
	EnvMaxHeaderRules     = "APP_DOMAIN_POLICY_MAX_HEADER_RULES"
	EnvMaxForwarders      = "APP_DOMAIN_POLICY_MAX_FORWARDERS"
	EnvMaxMatchHeaders    = "APP_DOMAIN_POLICY_MAX_MATCH_HEADERS"
	EnvMaxCacheRules      = "APP_DOMAIN_POLICY_MAX_CACHE_RULES"
	EnvMaxRegexLen        = "APP_DOMAIN_POLICY_MAX_REGEX_LEN"
	EnvMaxHeaderValueLen  = "APP_DOMAIN_POLICY_MAX_HEADER_VALUE_LEN"
	EnvMaxExemptEntries   = "APP_DOMAIN_POLICY_MAX_GEO_EXEMPT"
	EnvForwardTimeout     = "APP_FORWARDER_TIMEOUT"
	EnvForwardMaxTimeout  = "APP_FORWARDER_MAX_TIMEOUT"
	EnvForwardDialTimeout = "APP_FORWARDER_DIAL_TIMEOUT"
	EnvCacheMaxObject     = "APP_INGRESS_CACHE_MAX_OBJECT_BYTES"
	EnvCacheMaxTTL        = "APP_INGRESS_CACHE_MAX_TTL"
	EnvMaxErrorBody       = "APP_DOMAIN_POLICY_MAX_BODY_BYTES"

	EnvShieldMaxTrackedIPs    = "APP_SHIELD_MAX_TRACKED_IPS"
	EnvShieldRetryAfter       = "APP_SHIELD_RETRY_AFTER_SECONDS"
	EnvShieldMaxRetryAfter    = "APP_SHIELD_MAX_RETRY_AFTER_SECONDS"
	EnvShieldTarpitMax        = "APP_SHIELD_TARPIT_MAX"
	EnvShieldTarpitSlots      = "APP_SHIELD_TARPIT_SLOTS"
	EnvShieldMaxBotAgents     = "APP_SHIELD_MAX_BOT_AGENTS"
	EnvShieldAttackRate       = "APP_SHIELD_ATTACK_RATE_PER_MINUTE"
	EnvShieldAttackBurst      = "APP_SHIELD_ATTACK_BURST"
	EnvShieldAttackConcurrent = "APP_SHIELD_ATTACK_MAX_CONCURRENT"
	EnvShieldAttackMax        = "APP_SHIELD_ATTACK_MAX_DURATION"
	EnvShieldAttackDefault    = "APP_SHIELD_ATTACK_DEFAULT_DURATION"
	EnvShieldBotListFile      = "APP_SHIELD_BOT_LIST_FILE"
	EnvShieldRecommendedRate  = "APP_SHIELD_RECOMMENDED_RATE_PER_MINUTE"
	EnvShieldRecommendedBurst = "APP_SHIELD_RECOMMENDED_BURST"
	EnvShieldRecommendedConc  = "APP_SHIELD_RECOMMENDED_MAX_CONCURRENT"
)

// Limits caps the size of every policy section. Built from the environment
// with LimitsFromEnv; DefaultLimits is the zero-config value.
type Limits struct {
	MaxHeaderRules     int
	MaxForwarders      int
	MaxCacheRules      int
	MaxMatchHeaders    int
	MaxRegexLen        int
	MaxHeaderValueLen  int
	MaxListEntries     int
	MaxExemptEntries   int
	MaxBodyBytes       int
	ForwardTimeout     time.Duration
	ForwardMaxTimeout  time.Duration
	ForwardDialTimeout time.Duration
	CacheMaxObject     int64
	CacheMaxTTL        time.Duration

	ShieldMaxTrackedIPs    int
	ShieldRetryAfter       int
	ShieldMaxRetryAfter    int
	ShieldTarpitMax        time.Duration
	ShieldTarpitSlots      int
	ShieldMaxBotAgents     int
	ShieldAttackRate       int
	ShieldAttackBurst      int
	ShieldAttackConcurrent int
	ShieldAttackMax        time.Duration
	ShieldAttackDefault    time.Duration
	ShieldBotListFile      string

	ShieldRecommendedRate       int
	ShieldRecommendedBurst      int
	ShieldRecommendedConcurrent int
}

// DefaultLimits are the caps used when no environment override is set.
func DefaultLimits() Limits {
	return Limits{
		MaxHeaderRules:     50,
		MaxForwarders:      50,
		MaxMatchHeaders:    5,
		MaxCacheRules:      20,
		MaxRegexLen:        256,
		MaxHeaderValueLen:  4096,
		MaxListEntries:     64,
		MaxExemptEntries:   256,
		MaxBodyBytes:       64 << 10,
		ForwardTimeout:     30 * time.Second,
		ForwardMaxTimeout:  10 * time.Minute,
		ForwardDialTimeout: 5 * time.Second,
		CacheMaxObject:     2 << 20,
		CacheMaxTTL:        7 * 24 * time.Hour,

		ShieldMaxTrackedIPs:    20000,
		ShieldRetryAfter:       30,
		ShieldMaxRetryAfter:    3600,
		ShieldTarpitMax:        5 * time.Second,
		ShieldTarpitSlots:      256,
		ShieldMaxBotAgents:     128,
		ShieldAttackRate:       60,
		ShieldAttackBurst:      10,
		ShieldAttackConcurrent: 4,
		ShieldAttackMax:        24 * time.Hour,
		ShieldAttackDefault:    time.Hour,

		ShieldRecommendedRate:       600,
		ShieldRecommendedBurst:      100,
		ShieldRecommendedConcurrent: 50,
	}
}

// LimitsFromEnv overlays any set environment variable on DefaultLimits.
// Unparseable or non-positive values keep the default.
func LimitsFromEnv(getenv func(string) string) Limits {
	if getenv == nil {
		getenv = os.Getenv
	}
	l := DefaultLimits()
	intVar(getenv, EnvMaxHeaderRules, &l.MaxHeaderRules)
	intVar(getenv, EnvMaxForwarders, &l.MaxForwarders)
	intVar(getenv, EnvMaxMatchHeaders, &l.MaxMatchHeaders)
	intVar(getenv, EnvMaxCacheRules, &l.MaxCacheRules)
	intVar(getenv, EnvMaxRegexLen, &l.MaxRegexLen)
	intVar(getenv, EnvMaxHeaderValueLen, &l.MaxHeaderValueLen)
	intVar(getenv, EnvMaxExemptEntries, &l.MaxExemptEntries)
	intVar(getenv, EnvMaxErrorBody, &l.MaxBodyBytes)
	durVar(getenv, EnvForwardTimeout, &l.ForwardTimeout)
	durVar(getenv, EnvForwardMaxTimeout, &l.ForwardMaxTimeout)
	durVar(getenv, EnvForwardDialTimeout, &l.ForwardDialTimeout)
	durVar(getenv, EnvCacheMaxTTL, &l.CacheMaxTTL)
	intVar(getenv, EnvShieldMaxTrackedIPs, &l.ShieldMaxTrackedIPs)
	intVar(getenv, EnvShieldRetryAfter, &l.ShieldRetryAfter)
	intVar(getenv, EnvShieldMaxRetryAfter, &l.ShieldMaxRetryAfter)
	intVar(getenv, EnvShieldTarpitSlots, &l.ShieldTarpitSlots)
	intVar(getenv, EnvShieldMaxBotAgents, &l.ShieldMaxBotAgents)
	intVar(getenv, EnvShieldAttackRate, &l.ShieldAttackRate)
	intVar(getenv, EnvShieldAttackBurst, &l.ShieldAttackBurst)
	intVar(getenv, EnvShieldAttackConcurrent, &l.ShieldAttackConcurrent)
	intVar(getenv, EnvShieldRecommendedRate, &l.ShieldRecommendedRate)
	intVar(getenv, EnvShieldRecommendedBurst, &l.ShieldRecommendedBurst)
	intVar(getenv, EnvShieldRecommendedConc, &l.ShieldRecommendedConcurrent)
	durVar(getenv, EnvShieldTarpitMax, &l.ShieldTarpitMax)
	durVar(getenv, EnvShieldAttackMax, &l.ShieldAttackMax)
	durVar(getenv, EnvShieldAttackDefault, &l.ShieldAttackDefault)
	l.ShieldBotListFile = getenv(EnvShieldBotListFile)
	if v, err := strconv.ParseInt(getenv(EnvCacheMaxObject), 10, 64); err == nil && v > 0 {
		l.CacheMaxObject = v
	}
	return l
}

func intVar(getenv func(string) string, key string, dst *int) {
	if v, err := strconv.Atoi(getenv(key)); err == nil && v > 0 {
		*dst = v
	}
}

func durVar(getenv func(string) string, key string, dst *time.Duration) {
	if v, err := time.ParseDuration(getenv(key)); err == nil && v > 0 {
		*dst = v
	}
}
