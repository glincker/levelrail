package docker

import (
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/container"
)

// HardeningMode selects whether secure container defaults are applied.
type HardeningMode string

const (
	// HardeningOff applies nothing and reports nothing.
	HardeningOff HardeningMode = "off"
	// HardeningWarn applies nothing to containers; diagnostics report what
	// enforce would set. Explicit opt-out of the enforce default.
	HardeningWarn HardeningMode = "warn"
	// HardeningEnforce (the default) drops all capabilities except the minimal set, sets
	// no-new-privileges and a PID limit on every container Create makes.
	HardeningEnforce HardeningMode = "enforce"
)

const (
	envHardening     = "APP_CONTAINER_HARDENING"
	envHardeningCaps = "APP_CONTAINER_HARDENING_CAP_ADD"
	envHardeningPids = "APP_CONTAINER_PIDS_LIMIT"
	envReadOnlyRoot  = "APP_CONTAINER_READONLY_ROOTFS"
	envReadOnlyTmpMB = "APP_CONTAINER_READONLY_TMPFS_MB"

	// DefaultReadOnlyTmpfsMB sizes each automatic tmpfs of a read-only root.
	DefaultReadOnlyTmpfsMB int64 = 64

	// DefaultPidsLimit is generous enough for forking servers and database
	// backends while still stopping a fork bomb from exhausting the host.
	DefaultPidsLimit int64 = 4096

	securityOptNoNewPrivileges = "no-new-privileges"

	hardenedTmpfsOpts = "rw,noexec,nosuid,nodev,size=16m"
)

// MinimalCapabilities is what ordinary images need to start after a
// drop-all: entrypoints that chown data dirs and drop privileges (postgres,
// mysql, redis via gosu/su-exec: CHOWN, FOWNER, FSETID, DAC_OVERRIDE,
// SETUID, SETGID), nginx/node/python binding ports below 1024
// (NET_BIND_SERVICE), and init scripts signalling other users' processes
// (KILL). Docker's default set also grants NET_RAW, MKNOD, SETFCAP,
// SETPCAP, SYS_CHROOT and AUDIT_WRITE, deliberately left out.
var MinimalCapabilities = []string{
	"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL",
	"NET_BIND_SERVICE", "SETGID", "SETUID",
}

// HardeningConfig is the effective container hardening policy.
type HardeningConfig struct {
	Mode HardeningMode
	// PidsLimit is the per-container process cap; 0 or negative disables it.
	PidsLimit int64
	// ExtraCaps are operator-granted capabilities added on top of
	// MinimalCapabilities for every container.
	ExtraCaps []string
	// ReadOnlyRootfs is the fleet default for app containers that do not
	// set it themselves. Off unless APP_CONTAINER_READONLY_ROOTFS is true.
	ReadOnlyRootfs bool
	// ReadOnlyTmpfsMB sizes the automatic /tmp and /run tmpfs; 0 uses the default.
	ReadOnlyTmpfsMB int64
}

// HardeningReport describes what enforce sets, for the doctor endpoint.
type HardeningReport struct {
	Mode            HardeningMode
	Applied         bool
	CapDrop         []string
	CapAdd          []string
	NoNewPrivileges bool
	PidsLimit       int64
}

// ParseHardeningMode validates a mode string; empty means the default.
func ParseHardeningMode(s string) (HardeningMode, error) {
	switch m := HardeningMode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return HardeningEnforce, nil
	case HardeningOff, HardeningWarn, HardeningEnforce:
		return m, nil
	default:
		return HardeningEnforce, fmt.Errorf("docker: %s=%q is not one of off, warn, enforce", envHardening, s)
	}
}

// HardeningFromEnv reads the hardening policy from the environment. On an
// invalid value it returns the safe default (enforce) together with the
// error. runtime.Rootless auto-disables PidsLimit unless
// APP_CONTAINER_PIDS_LIMIT is set explicitly: rootless Docker without a
// delegated cgroup v2 controller rejects a pids-limit HostConfig at
// container-create time, so imposing it unconditionally would break every
// deploy on such a host. CapDrop, CapAdd and no-new-privileges are
// unaffected: those operate inside the container's own user namespace
// regardless of rootless mode, so nothing needs to come off the minimal
// capability list for Podman or rootless Docker.
func HardeningFromEnv(runtime RuntimeInfo) (HardeningConfig, error) {
	cfg := HardeningConfig{PidsLimit: DefaultPidsLimit}
	mode, firstErr := ParseHardeningMode(os.Getenv(envHardening))
	cfg.Mode = mode
	pidsExplicit := false
	if v := strings.TrimSpace(os.Getenv(envHardeningPids)); v != "" {
		pidsExplicit = true
		n, err := strconv.ParseInt(v, 10, 64)
		switch {
		case err != nil || n < 0:
			if firstErr == nil {
				firstErr = fmt.Errorf("docker: %s=%q is not a non-negative integer", envHardeningPids, v)
			}
		default:
			cfg.PidsLimit = n
		}
	}
	if !pidsExplicit && runtime.Rootless {
		cfg.PidsLimit = 0
	}
	if v := strings.TrimSpace(os.Getenv(envReadOnlyRoot)); v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("docker: %s=%q is not a boolean", envReadOnlyRoot, v)
		}
		cfg.ReadOnlyRootfs = err == nil && on
	}
	if v := strings.TrimSpace(os.Getenv(envReadOnlyTmpMB)); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			if firstErr == nil {
				firstErr = fmt.Errorf("docker: %s=%q is not a positive integer", envReadOnlyTmpMB, v)
			}
		} else {
			cfg.ReadOnlyTmpfsMB = n
		}
	}
	for _, c := range strings.Split(os.Getenv(envHardeningCaps), ",") {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			cfg.ExtraCaps = append(cfg.ExtraCaps, strings.TrimPrefix(c, "CAP_"))
		}
	}
	return cfg, firstErr
}

// WithHardening overrides the policy NewClient reads from the environment.
func WithHardening(cfg HardeningConfig) ClientOption {
	return func(c *Client) { c.hardening = cfg }
}

func (h HardeningConfig) enforced() bool { return h.Mode == HardeningEnforce }

func (h HardeningConfig) capAdd(extra []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range [][]string{MinimalCapabilities, h.ExtraCaps, extra} {
		for _, c := range group {
			c = strings.TrimPrefix(strings.ToUpper(c), "CAP_")
			if c != "" && !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Report returns what enforce sets, and whether it is actually applied.
func (h HardeningConfig) Report() HardeningReport {
	if h.Mode == HardeningOff {
		return HardeningReport{Mode: h.Mode}
	}
	return HardeningReport{
		Mode:            h.Mode,
		Applied:         h.enforced(),
		CapDrop:         []string{"ALL"},
		CapAdd:          h.capAdd(nil),
		NoNewPrivileges: true,
		PidsLimit:       h.PidsLimit,
	}
}

// apply hardens hc in enforce mode; spec.CapAdd survives the drop-all.
func (h HardeningConfig) apply(hc *container.HostConfig, spec ContainerSpec) {
	if spec.Hardened {
		hc.CapDrop = []string{"ALL"}
		hc.CapAdd = spec.HardenedCapAdd
		hc.SecurityOpt = append(hc.SecurityOpt, securityOptNoNewPrivileges)
		if hc.PidsLimit == nil {
			limit := DefaultPidsLimit
			if h.PidsLimit > 0 {
				limit = h.PidsLimit
			}
			hc.PidsLimit = &limit
		}
		return
	}
	if !h.enforced() {
		return
	}
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = h.capAdd(spec.CapAdd)
	if !spec.NoNewPrivilegesOff {
		hc.SecurityOpt = append(hc.SecurityOpt, securityOptNoNewPrivileges)
	}
	if h.PidsLimit > 0 && hc.PidsLimit == nil {
		limit := h.PidsLimit
		hc.PidsLimit = &limit
	}
}

func logHardeningEnv(err error) {
	if err != nil {
		slog.Warn("container hardening config invalid, using defaults", slog.String("error", err.Error()))
	}
}
