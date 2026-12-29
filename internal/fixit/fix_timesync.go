package fixit

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// TimeSyncFixID is the fix that turns time sync on for the control plane host.
const TimeSyncFixID = "host.timesync.enable"

const (
	timeSyncCheckID = "clock_skew"
	timeSyncCommand = "sudo timedatectl set-ntp true"
)

// TimeSyncDeps reads the host and runs fixed commands on it.
type TimeSyncDeps struct {
	Host func() HostEnv
	GOOS string
	// Exec runs a fixed argument list, no shell, and returns its output.
	Exec func(ctx context.Context, argv ...string) ([]byte, error)
}

// timeDaemons are units that already keep the clock and must not be displaced.
var timeDaemons = []string{"chrony.service", "chronyd.service", "ntp.service", "ntpd.service", "ntpsec.service", "openntpd.service"}

// offReason returns "" only when sync is known to be off and safe to turn on.
func (d TimeSyncDeps) offReason(ctx context.Context) string {
	// ref: cf65a3e94285
	if d.GOOS != "linux" {
		return "time sync is changed on Linux only"
	}
	if d.Host().Mode == RunDocker {
		return "the control plane runs in a container, which does not own the host clock"
	}
	out, err := d.Exec(ctx, "timedatectl", "show", "--property=CanNTP", "--property=NTP")
	if err != nil {
		return "timedatectl is not available"
	}
	props := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	switch {
	case props["NTP"] == "yes":
		return "time sync is on"
	case props["NTP"] != "no":
		return "the time sync state is not readable"
	case props["CanNTP"] != "yes":
		return "no time sync service is installed"
	}
	// is-active exits non zero when a unit is stopped, so the states are what count.
	out, _ = d.Exec(ctx, append([]string{"systemctl", "is-active"}, timeDaemons...)...)
	states := strings.Fields(string(out))
	if len(states) != len(timeDaemons) {
		return "the running time services are not readable"
	}
	for i, s := range states {
		if s != "inactive" && s != "failed" && s != "unknown" {
			return strings.TrimSuffix(timeDaemons[i], ".service") + " already keeps the clock"
		}
	}
	return ""
}

func (d TimeSyncDeps) blocked() string {
	switch h := d.Host(); {
	case h.Mode != RunSystemd:
		return "The control plane is not running as a systemd service on Linux, so run the command on the host."
	case !h.Root:
		return "The control plane is not running as root, so run the command on the host."
	}
	return ""
}

func (d TimeSyncDeps) detect(ctx context.Context) (Applicability, error) {
	if why := d.offReason(ctx); why != "" {
		return Applicability{Changes: []Change{}, Detail: why, Signature: "ok"}, nil
	}
	a := Applicability{Failing: true, Changes: []Change{}, Detail: "time sync is off", Signature: "ntp-off"}
	if why := d.blocked(); why != "" {
		a.Kind, a.Reason, a.Command = KindGuided, why, timeSyncCommand
		return a, nil
	}
	a.Targets = 1
	a.Changes = []Change{{
		Label:  "Turn time sync on",
		Detail: "now off. Runs timedatectl set-ntp true. To undo: timedatectl set-ntp false",
	}}
	return a, nil
}

// TimeSyncFix turns on the host's own time sync; it installs nothing and never sets the time.
func TimeSyncFix(d TimeSyncDeps) Fix {
	return Fix{
		ID: TimeSyncFixID, CheckID: timeSyncCheckID, Subject: "host", Kind: KindAuto,
		Title: "Turn on time sync",
		Why:   "A drifting clock breaks certificates, sign in codes and signed requests.",
		Risk:  RiskSafe, Reversible: true, NoStanding: true, Needs: "root",
		Detect: d.detect,
		Run: func(ctx context.Context, _ Input) error {
			if d.blocked() != "" || d.offReason(ctx) != "" {
				return ErrCannotFixHere
			}
			out, err := d.Exec(ctx, "timedatectl", "set-ntp", "true")
			if err != nil {
				return errors.Join(ErrCannotFixHere, fmt.Errorf("turn time sync on: %w: %s", err, strings.TrimSpace(string(out))))
			}
			return nil
		},
	}
}
