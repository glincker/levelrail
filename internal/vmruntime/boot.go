package vmruntime

import (
	"fmt"
	"strings"
	"time"
)

// Env names for the first boot window. They seed the settings file at init.
const (
	EnvFirstBootTimeout = "APP_VM_FIRST_BOOT_TIMEOUT"
	EnvFirstBootMax     = "APP_VM_FIRST_BOOT_MAX"
	EnvFirstBootStall   = "APP_VM_FIRST_BOOT_STALL"
	EnvSetupAttempts    = "APP_VM_SETUP_ATTEMPTS"
)

// A first boot downloads and installs packages, so it gets far longer than a normal start.
const (
	DefaultFirstBootTimeout = 20 * time.Minute
	DefaultFirstBootMax     = 45 * time.Minute
	DefaultFirstBootStall   = 5 * time.Minute
	// DefaultSetupAttempts is how many failed setup boots pass before recreating is advised.
	DefaultSetupAttempts = 3
)

// Setup is present until a start has provisioned the guest and installed the control plane.
type Setup struct {
	// ControlPlaneBin and ControlPlaneSHA let a later `vm start` finish an interrupted init.
	ControlPlaneBin string `json:"control_plane_bin,omitempty"`
	ControlPlaneSHA string `json:"control_plane_sha256,omitempty"`
	// ControlPlaneTag is the release of a binary init fetched, empty for any other.
	ControlPlaneTag string `json:"control_plane_tag,omitempty"`
	Failures        int    `json:"failures,omitempty"`
	// Stage is the last provisioning step the guest reported.
	Stage     string `json:"stage,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

// SetupIncomplete reports a guest that never finished setup, so it holds no apps or data. Rebuilt
// settings never claim that, since the VM may hold both.
func (s Settings) SetupIncomplete() bool { return !s.Rebuilt && (s.Setup != nil || s.Applied == nil) }

// RecreateAdvised reports that resuming has failed often enough, or the guest cannot be repaired.
func (s Settings) RecreateAdvised(env Lookup) bool {
	// ref: 7ca6bceb1c43
	if s.Setup == nil || s.Rebuilt {
		return false
	}
	limit := s.SetupAttempts
	if limit <= 0 {
		if n, err := IntEnv(env, EnvSetupAttempts, DefaultSetupAttempts); err == nil && n > 0 {
			limit = n
		} else {
			limit = DefaultSetupAttempts
		}
	}
	return s.Setup.Failures >= limit || s.Setup.Stage == StageRepairFailed
}

// StageRepairFailed is reported by the guest when its package database could not be repaired.
const StageRepairFailed = "failed:repair"

// BootWindow bounds how long a start may run before the guest has to have passed its isolation check.
type BootWindow struct {
	// Base is the normal limit. Max is the hard ceiling, reachable only while progress is seen.
	Base, Max time.Duration
	// Stall is how recent progress must be to keep waiting past Base. Zero never extends.
	Stall time.Duration
}

func storedDuration(stored string, env Lookup, name string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(stored)
	if raw == "" {
		raw, _ = env(name)
		raw = strings.TrimSpace(raw)
	}
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as %s, got %q", name, def, raw)
	}
	return d, nil
}

// Window is the boot window of the next start: the short fixed one once setup is complete.
func (s Settings) Window(env Lookup) (BootWindow, error) {
	normal, err := BootTimeout(env)
	if err != nil {
		return BootWindow{}, err
	}
	if !s.SetupIncomplete() {
		return BootWindow{Base: normal, Max: normal}, nil
	}
	var w BootWindow
	if w.Base, err = storedDuration(s.FirstBootTimeout, env, EnvFirstBootTimeout, DefaultFirstBootTimeout); err != nil {
		return w, err
	}
	if w.Max, err = storedDuration(s.FirstBootMax, env, EnvFirstBootMax, DefaultFirstBootMax); err != nil {
		return w, err
	}
	if w.Stall, err = storedDuration(s.FirstBootStall, env, EnvFirstBootStall, DefaultFirstBootStall); err != nil {
		return w, err
	}
	// A longer normal limit is a deliberate choice for a slow Mac, so setup never gets less.
	w.Base = max(w.Base, normal)
	w.Max = max(w.Max, w.Base)
	return w, nil
}

// seedBoot fills the first boot fields from env, validating each.
func (s *Settings) seedBoot(env Lookup) error {
	for _, f := range []struct {
		name string
		def  time.Duration
		dst  *string
	}{
		{EnvFirstBootTimeout, DefaultFirstBootTimeout, &s.FirstBootTimeout},
		{EnvFirstBootMax, DefaultFirstBootMax, &s.FirstBootMax},
		{EnvFirstBootStall, DefaultFirstBootStall, &s.FirstBootStall},
	} {
		d, err := storedDuration("", env, f.name, f.def)
		if err != nil {
			return err
		}
		*f.dst = d.String()
	}
	n, err := IntEnv(env, EnvSetupAttempts, DefaultSetupAttempts)
	if err != nil {
		return err
	}
	if n < 1 {
		return fmt.Errorf("%s must be at least 1", EnvSetupAttempts)
	}
	s.SetupAttempts = n
	return nil
}
