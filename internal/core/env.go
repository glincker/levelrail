package core

import (
	"crypto/ecdsa"
	"strconv"
	"strings"
	"time"
)

// Environment names that seed the decision engine settings.
const (
	EnvMode           = "LEVELRAIL_CORE_MODE"
	EnvPath           = "LEVELRAIL_CORE_PATH"
	EnvStartTimeout   = "LEVELRAIL_CORE_START_TIMEOUT"
	EnvCallTimeout    = "LEVELRAIL_CORE_CALL_TIMEOUT"
	EnvBackoffBase    = "LEVELRAIL_CORE_RESTART_BACKOFF"
	EnvBackoffMax     = "LEVELRAIL_CORE_RESTART_BACKOFF_MAX"
	EnvHealthInterval = "LEVELRAIL_CORE_HEALTH_INTERVAL"
	EnvHealthFailures = "LEVELRAIL_CORE_HEALTH_FAILURES"
	EnvMaxMsgBytes    = "LEVELRAIL_CORE_MAX_MSG_BYTES"
	EnvStopGrace      = "LEVELRAIL_CORE_STOP_GRACE"
	// EnvSocket tells the child engine where to listen.
	EnvSocket = "LEVELRAIL_CORE_SOCKET"
	// EnvRole tells the child engine which role to run; unset means decider.
	EnvRole = "LEVELRAIL_CORE_ROLE"
)

// Mode selects whether an external engine may be used.
type Mode string

// Supported modes: auto uses a verified engine when one is configured, off never starts one.
const (
	ModeAuto Mode = "auto"
	ModeOff  Mode = "off"
)

const defaultStopGrace = 2 * time.Second

// Config holds the engine settings. Env only seeds defaults; the public key is never read from env.
type Config struct {
	Mode           Mode
	Path           string
	StartTimeout   time.Duration
	CallTimeout    time.Duration
	BackoffBase    time.Duration
	BackoffMax     time.Duration
	HealthInterval time.Duration
	HealthFailures int
	MaxMsgBytes    int
	// StopGrace bounds how long an exited engine may be held up by a child that kept its output open.
	StopGrace time.Duration
	Key       *ecdsa.PublicKey
	// ChildEnv is extra environment for the child, set by tests only.
	ChildEnv []string
	// Shutdown closes on the stop signal, ahead of ctx, so an engine exit is not treated as a crash.
	Shutdown <-chan struct{}
}

// LoadConfig reads the seeds from getenv; invalid values fall back to the defaults.
func LoadConfig(getenv func(string) string) Config {
	// ref: aabe37af50e4
	c := Config{
		Mode:           ModeAuto,
		Path:           strings.TrimSpace(getenv(EnvPath)),
		StartTimeout:   durationEnv(getenv, EnvStartTimeout, 5*time.Second),
		CallTimeout:    durationEnv(getenv, EnvCallTimeout, 2*time.Second),
		BackoffBase:    durationEnv(getenv, EnvBackoffBase, time.Second),
		BackoffMax:     durationEnv(getenv, EnvBackoffMax, 60*time.Second),
		HealthInterval: durationEnv(getenv, EnvHealthInterval, 5*time.Second),
		HealthFailures: intEnv(getenv, EnvHealthFailures, 3),
		MaxMsgBytes:    intEnv(getenv, EnvMaxMsgBytes, 4<<20),
		StopGrace:      durationEnv(getenv, EnvStopGrace, defaultStopGrace),
		Key:            EmbeddedKey(),
	}
	if strings.EqualFold(strings.TrimSpace(getenv(EnvMode)), string(ModeOff)) {
		c.Mode = ModeOff
	}
	return c
}

func durationEnv(getenv func(string) string, name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(getenv(name))); err == nil && d > 0 {
		return d
	}
	return def
}

func intEnv(getenv func(string) string, name string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(getenv(name))); err == nil && n > 0 {
		return n
	}
	return def
}

// State describes the engine supervisor for status displays and logs.
type State string

// Supervisor states.
const (
	StateDisabled           State = "disabled"
	StateAbsent             State = "absent"
	StateStarting           State = "starting"
	StateReady              State = "ready"
	StateRestarting         State = "restarting"
	StateUnverified         State = "unverified"
	StateVerificationFailed State = "verification_failed"
	StateIncompatible       State = "incompatible"
	StateUnsupported        State = "unsupported"
	// StateIdle, StateUpdateNeeded and StateNotIsolated are used by the link role only.
	StateIdle         State = "idle"
	StateUpdateNeeded State = "update_needed"
	// StateNotIsolated means the link role was not started because it could not be locked down.
	StateNotIsolated State = "not_isolated"
)

// Status is a snapshot of the supervisor; it never carries paths or keys.
type Status struct {
	State         State
	EngineVersion string
	Restarts      int
	Since         time.Time
	ProtocolMinor int32
	Services      []string
	Usage         map[string]ServiceUsage
}
