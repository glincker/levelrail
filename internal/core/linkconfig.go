package core

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	api "github.com/glincker/levelrail/coreapi"
)

// Environment names that seed the link role settings.
const (
	EnvLinkMode          = "LEVELRAIL_CORE_LINK_MODE"
	EnvLinkStartTimeout  = "LEVELRAIL_CORE_LINK_START_TIMEOUT"
	EnvLinkCallTimeout   = "LEVELRAIL_CORE_LINK_CALL_TIMEOUT"
	EnvLinkBackoffBase   = "LEVELRAIL_CORE_LINK_RESTART_BACKOFF"
	EnvLinkBackoffMax    = "LEVELRAIL_CORE_LINK_RESTART_BACKOFF_MAX"
	EnvLinkMaxMsgBytes   = "LEVELRAIL_CORE_LINK_MAX_MSG_BYTES"
	EnvLinkStateMaxBytes = "LEVELRAIL_CORE_LINK_STATE_MAX_BYTES"
	EnvLinkMaxInflight   = "LEVELRAIL_CORE_LINK_MAX_INFLIGHT"
	EnvLinkUser          = "LEVELRAIL_CORE_LINK_USER"
	EnvLinkMemoryMax     = "LEVELRAIL_CORE_LINK_MEMORY_MAX_BYTES"
	EnvLinkProcsMax      = "LEVELRAIL_CORE_LINK_PROCS_MAX"
)

// MinLinkEngineVersion is the oldest engine that may be given link state. It is compiled in on
// purpose: a setting could be lowered to reach an engine with a known flaw.
const MinLinkEngineVersion = "0.4.0"

// LinkConfig holds the link role settings. Engine carries the shared path and key.
type LinkConfig struct {
	Engine Config
	// Enabled is the seed for the switch; off means no process and no listener.
	Enabled bool
	// CallTimeout bounds calls that may cross the network to the other server.
	CallTimeout   time.Duration
	StateMaxBytes int
	MaxInflight   int
	// User is the unprivileged system account the process runs as; the installer creates it.
	User string
	// MemoryMaxBytes caps memory: for all its processes together in a cgroup, else for each of them.
	MemoryMaxBytes int
	// ProcsMax caps its processes and threads together.
	ProcsMax int
	// Blocked, when set, is why the process must never start on this server.
	Blocked string
}

const defaultLinkUser = "levelrail-link"

// LoadLinkConfig derives the link role settings from the engine settings and its own seeds.
func LoadLinkConfig(getenv func(string) string, engine Config) LinkConfig {
	// ref: 7297a052879f
	engine.StartTimeout = durationEnv(getenv, EnvLinkStartTimeout, 5*time.Second)
	engine.BackoffBase = durationEnv(getenv, EnvLinkBackoffBase, time.Second)
	engine.BackoffMax = durationEnv(getenv, EnvLinkBackoffMax, 60*time.Second)
	engine.MaxMsgBytes = intEnv(getenv, EnvLinkMaxMsgBytes, 1<<20)
	name := strings.TrimSpace(getenv(EnvLinkUser))
	if name == "" {
		name = defaultLinkUser
	}
	return LinkConfig{
		User: name, MemoryMaxBytes: intEnv(getenv, EnvLinkMemoryMax, 512<<20), ProcsMax: intEnv(getenv, EnvLinkProcsMax, 256),
		Engine:        engine,
		Enabled:       engine.Mode != ModeOff && strings.EqualFold(strings.TrimSpace(getenv(EnvLinkMode)), "on"),
		CallTimeout:   durationEnv(getenv, EnvLinkCallTimeout, 15*time.Second),
		StateMaxBytes: intEnv(getenv, EnvLinkStateMaxBytes, 64<<10),
		MaxInflight:   intEnv(getenv, EnvLinkMaxInflight, 16),
	}
}

func (c LinkConfig) limits() api.LinkLimits {
	return api.LinkLimits{MaxMessageBytes: int64(c.Engine.MaxMsgBytes), MaxStateBytes: int64(c.StateMaxBytes), MaxInflight: int64(c.MaxInflight)}
}

// LinkBackend is the server side of the link role: it answers the role's requests and supplies the
// listen addresses and stored link states for every fresh process. Limits are filled in by the supervisor.
type LinkBackend interface {
	api.LinkHost
	LinkStart(ctx context.Context) (api.LinkStart, error)
}

// LinkRoleStatus is a snapshot of the link role; it never carries paths, keys or link state.
type LinkRoleStatus struct {
	State         State
	Enabled       bool
	EngineVersion string
	MinVersion    string
	Restarts      int
	Since         time.Time
}

// Available reports whether linking can be used now.
func (s LinkRoleStatus) Available() bool { return s.State == StateReady }

var linkRole atomic.Pointer[LinkSupervisor]

// SetLinkRole installs the process wide link role; nil clears it.
func SetLinkRole(s *LinkSupervisor) { linkRole.Store(s) }

// LinkRole returns the installed link role, or nil. A nil role is valid and always unavailable.
func LinkRole() *LinkSupervisor { return linkRole.Load() }

func errLinkUnavailable(st State) error {
	return &api.LinkError{Code: api.LinkCodeUnavailable, Message: "link role is " + string(st)}
}

// versionAtLeast compares X.Y.Z versions. A malformed version or a pre-release of the minimum is too old.
func versionAtLeast(have, minimum string) bool {
	h, hPre, ok := splitVersion(have)
	m, _, okMin := splitVersion(minimum)
	if !ok || !okMin {
		return false
	}
	for i := range h {
		if h[i] != m[i] {
			return h[i] > m[i]
		}
	}
	return !hPre
}

func splitVersion(s string) (out [3]int, pre, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "+")
	s, _, pre = strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) != len(out) {
		return out, pre, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, pre, false
		}
		out[i] = n
	}
	return out, pre, true
}
