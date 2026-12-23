// Package buildkitd supervises the managed rootless buildkitd container that
// serves source builds on engines without an embedded BuildKit (ADR 046).
package buildkitd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

const (
	// ContainerName is the single managed daemon per node.
	ContainerName = "levelrail-buildkitd"
	// VolumeName holds the daemon state and local cache.
	VolumeName = "levelrail-buildkit-state"

	// DefaultImageRef tracks the moby/buildkit client in go.mod.
	DefaultImageRef = "docker.io/moby/buildkit:v0.34.1-rootless"
	// DefaultDigest stays empty until verified on a real host, so
	// APP_BUILDKIT_IMAGE must supply a pinned reference until then.
	DefaultDigest = ""

	defaultGCKeepDuration = 168 * time.Hour
	defaultHealthTimeout  = 5 * time.Second
	defaultIdleStop       = 30 * time.Minute
	defaultRestartBackoff = 5 * time.Second
	defaultBackoffMax     = 5 * time.Minute
	defaultUpgradeWait    = 10 * time.Minute

	// UsernsRootful keeps a rootful engine from mapping container root to
	// host root; rootless uses keep-id so the socket owner matches the user.
	usernsRootful  = "auto"
	usernsRootless = "keep-id"
	fuseDevice     = "/dev/fuse"

	containerSocketDir = "/run/levelrail-buildkit"
	socketName         = "buildkitd.sock"
	sha256Prefix       = "@sha256:"
)

var (
	// ErrImageNotPinned rejects an image reference without a sha256 digest.
	ErrImageNotPinned = errors.New("buildkitd: image must be pinned by sha256 digest (set APP_BUILDKIT_IMAGE)")
	// ErrUnavailable means the daemon is not healthy after one restart.
	ErrUnavailable = errors.New("buildkitd: buildkit_unavailable")
	// ErrUpgradePending means an image upgrade waits for in-flight builds.
	ErrUpgradePending = errors.New("buildkitd: upgrade waiting for in-flight builds")
	// ErrBackoff means a recent start failed and the next try is not due yet.
	ErrBackoff = errors.New("buildkitd: restart backing off")
)

// Config holds the supervisor settings, read from APP_BUILDKIT_* env.
type Config struct {
	Image       string
	Snapshotter string
	// GCKeepMB is the max used cap in MB (APP_BUILDKIT_GC_KEEP_MB); 0 sizes it from the disk.
	GCKeepMB      int64
	GCReservedMB  int64
	GCMinFreePct  int64
	GCSourceKeep  time.Duration
	GCSourceMaxMB int64
	// DiskPath is the path whose filesystem sizes the GC budget.
	DiskPath      string
	GCKeepFor     time.Duration
	HealthTimeout time.Duration
	IdleStop      time.Duration
	SocketDir     string
	ConfigDir     string

	Rootless       bool
	RestartBackoff time.Duration
	BackoffMax     time.Duration
	UpgradeWait    time.Duration
	// SecurityOpt holds relaxations the preflight proved necessary (ADR 046).
	// Empty by default: none is applied on a guess.
	SecurityOpt []string
	// MirrorPrefix returns the live registry.mirror_prefix at reconcile time.
	// Nil keeps the env seeded image.
	MirrorPrefix func(context.Context) string
	// PidsLimit returns the live build.buildkitd_pids_limit at reconcile time; nil or 0 sets no limit.
	PidsLimit func(context.Context) int
	// CPUShares is the container CPU weight (APP_BUILDKIT_CPU_SHARES), below the engine default of 1024 so builds yield to the control plane; 0 leaves the default.
	CPUShares int64
}

// SocketAddr is the unix address a BuildKit client dials.
func (c Config) SocketAddr() string {
	return "unix://" + filepath.Join(c.SocketDir, socketName)
}

// ConfigFromEnv reads the settings. Rootless puts the socket under
// XDG_RUNTIME_DIR, rootful under APP_DATA_DIR, as ADR 046 requires.
func ConfigFromEnv(get func(string) string, rootless bool) (Config, error) {
	cfg, err := settingsFromEnv(get, rootless)
	if err != nil {
		return Config{}, err
	}
	if rootless {
		xdg := get("XDG_RUNTIME_DIR")
		if xdg == "" {
			return Config{}, errors.New("buildkitd: rootless needs XDG_RUNTIME_DIR")
		}
		cfg.SocketDir = filepath.Join(xdg, "levelrail", "buildkit")
		cfg.ConfigDir = filepath.Join(xdg, "levelrail", "buildkit-conf")
		return cfg, nil
	}
	data := get("APP_DATA_DIR")
	if data == "" {
		return Config{}, errors.New("buildkitd: rootful needs APP_DATA_DIR")
	}
	cfg.SocketDir = filepath.Join(data, "buildkit", "run")
	cfg.ConfigDir = filepath.Join(data, "buildkit", "conf")
	return cfg, nil
}

// SettingsFromEnv reads every setting except the host directories, for the
// engine-API-only path that keeps the socket and config inside the container.
func SettingsFromEnv(get func(string) string) (Config, error) {
	return settingsFromEnv(get, true)
}

func settingsFromEnv(get func(string) string, rootless bool) (Config, error) {
	cfg := Config{
		Image:         DefaultImageRef,
		Snapshotter:   "auto",
		GCSourceKeep:  defaultGCSourceKeep,
		GCSourceMaxMB: defaultGCSourceMaxMB,
		GCKeepFor:     defaultGCKeepDuration,
		HealthTimeout: defaultHealthTimeout,
		IdleStop:      defaultIdleStop,

		Rootless:       rootless,
		RestartBackoff: defaultRestartBackoff,
		BackoffMax:     defaultBackoffMax,
		UpgradeWait:    defaultUpgradeWait,
	}
	if DefaultDigest != "" {
		cfg.Image += "@" + DefaultDigest
	}
	if v := get("APP_BUILDKIT_IMAGE"); v != "" {
		cfg.Image = v
	}
	cfg.Image = registrymirror.Apply(cfg.Image, get("APP_REGISTRY_MIRROR_PREFIX"))
	if v := get("APP_BUILDKIT_SNAPSHOTTER"); v != "" {
		switch v {
		case "auto", "overlayfs", "fuse-overlayfs", "native":
			cfg.Snapshotter = v
		default:
			return Config{}, fmt.Errorf("buildkitd: unknown APP_BUILDKIT_SNAPSHOTTER %q", v)
		}
	}
	if v := get("APP_BUILDKIT_GC_KEEP_MB"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("buildkitd: bad APP_BUILDKIT_GC_KEEP_MB %q", v)
		}
		cfg.GCKeepMB = n
	}
	ints := []struct {
		key string
		dst *int64
		max int64
	}{
		{"APP_BUILDKIT_GC_RESERVED_MB", &cfg.GCReservedMB, 0},
		{"APP_BUILDKIT_GC_MIN_FREE_PERCENT", &cfg.GCMinFreePct, 99},
		{"APP_BUILDKIT_GC_SOURCE_MAX_MB", &cfg.GCSourceMaxMB, 0},
	}
	for _, i := range ints {
		v := get(i.key)
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 || (i.max > 0 && n > i.max) {
			return Config{}, fmt.Errorf("buildkitd: bad %s %q", i.key, v)
		}
		*i.dst = n
	}
	cfg.CPUShares = defaultCPUShares
	if v := get("APP_BUILDKIT_CPU_SHARES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || (n > 0 && n < 2) {
			return Config{}, fmt.Errorf("buildkitd: bad APP_BUILDKIT_CPU_SHARES %q", v)
		}
		cfg.CPUShares = n
	}
	cfg.DiskPath = get("APP_BUILDKIT_GC_DISK_PATH")
	durations := []struct {
		key string
		dst *time.Duration
	}{
		{"APP_BUILDKIT_GC_KEEP_DURATION", &cfg.GCKeepFor},
		{"APP_BUILDKIT_GC_SOURCE_KEEP", &cfg.GCSourceKeep},
		{"APP_BUILDKIT_HEALTH_TIMEOUT", &cfg.HealthTimeout},
		{"APP_BUILDKIT_IDLE_STOP", &cfg.IdleStop},
		{"APP_BUILDKIT_RESTART_BACKOFF", &cfg.RestartBackoff},
		{"APP_BUILDKIT_RESTART_BACKOFF_MAX", &cfg.BackoffMax},
		{"APP_BUILDKIT_UPGRADE_WAIT", &cfg.UpgradeWait},
	}
	for _, d := range durations {
		v := get(d.key)
		if v == "" {
			continue
		}
		if v == "0" {
			*d.dst = 0
			continue
		}
		parsed, err := time.ParseDuration(v)
		if err != nil || parsed < 0 {
			return Config{}, fmt.Errorf("buildkitd: bad %s %q", d.key, v)
		}
		*d.dst = parsed
	}
	return cfg, nil
}

// CheckPinned refuses an image reference without a full sha256 digest.
func CheckPinned(image string) error {
	i := strings.Index(image, sha256Prefix)
	if i < 0 || len(image)-i-len(sha256Prefix) != 64 {
		return ErrImageNotPinned
	}
	return nil
}

// tomlBody renders buildkitd.toml: the GC policy plus the snapshotter choice.
// total is the byte size of the disk holding BuildKit state, 0 when unknown.
func (c Config) tomlBody(total int64) string {
	var b strings.Builder
	b.WriteString("[worker.oci]\n  gc = true\n")
	if c.Snapshotter != "auto" {
		fmt.Fprintf(&b, "  snapshotter = %q\n", c.Snapshotter)
	}
	b.WriteString(c.gcPolicyTOML(total))
	b.WriteString(mirrorTOML(registrymirror.Current(context.Background())))
	return b.String()
}

// mirrorTOML points the daemon's base image and frontend pulls at the image mirror.
func mirrorTOML(m registrymirror.Mirror) string {
	targets := m.Targets()
	var b strings.Builder
	for _, host := range slices.Sorted(maps.Keys(targets)) {
		fmt.Fprintf(&b, "[registry.%q]\n  mirrors = [%q]\n", host, targets[host])
	}
	return b.String()
}

func ensureDir0700(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700) //nolint:gosec // directories need the execute bit
}

// TOMLBody renders buildkitd.toml for callers that deliver it without a host
// bind mount.
func (c Config) TOMLBody(total int64) string { return c.tomlBody(total) }
