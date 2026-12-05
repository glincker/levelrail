package hostdiag

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

const timerWants = "/etc/systemd/system/timers.target.wants/"

func updates(status, reason, source string) HardeningCheck {
	// ref: 90154a04e574
	return HardeningCheck{ID: CheckSecurityUpdates, Status: status, Reason: reason, Source: source}
}

func (h hostFiles) updatesCheck(r HardeningReport) HardeningCheck {
	if r.Family == FamilyDebian {
		return h.aptCheck()
	}
	return h.dnfCheck(r.Distro)
}

// timerState is "masked", "enabled" or "" when neither can be proven.
func (h hostFiles) timerState(name string) string {
	if target, err := os.Readlink(h.at("/etc/systemd/system/" + name)); err == nil && target == "/dev/null" {
		return "masked"
	}
	if _, err := os.Lstat(h.at(timerWants + name)); err == nil {
		return "enabled"
	}
	return ""
}

var (
	aptSetting = regexp.MustCompile(`(?i)^APT::Periodic::([A-Za-z-]+)\s+"([^"]*)"\s*;$`)
	aptBlock   = regexp.MustCompile(`(?i)(^|\s|;)(APT(::Periodic)?\s*(\{|$)|#(include|clear)\b)|/\*`)
)

func (h hostFiles) aptCheck() HardeningCheck {
	if _, err := os.Stat(h.at("/usr/bin/unattended-upgrade")); errors.Is(err, fs.ErrNotExist) {
		return updates(HardeningFail, ReasonNotInstalled, "")
	} else if err != nil {
		return updates(HardeningUnknown, readFailureReason(err), "")
	}
	files, err := h.glob("/etc/apt/apt.conf.d/*")
	if err != nil {
		return updates(HardeningUnknown, readFailureReason(err), "")
	}
	// apt.conf is read after the directory, so it wins.
	main, err := h.glob("/etc/apt/apt.conf")
	if err != nil || len(files) > maxConfigFiles {
		return updates(HardeningUnknown, ReasonUnparsed, "")
	}
	values, sources, securityOrigin := map[string]string{}, map[string]string{}, false
	for _, f := range append(files, main...) {
		text, err := h.read(f)
		if err != nil {
			return updates(HardeningUnknown, readFailureReason(err), f)
		}
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "//") {
				continue
			}
			if aptBlock.MatchString(line) {
				return updates(HardeningUnknown, ReasonUnparsed, f)
			}
			if strings.Contains(line, "-security") || strings.Contains(line, "Debian-Security") {
				securityOrigin = true
			}
			if m := aptSetting.FindStringSubmatch(line); m != nil {
				k := strings.ToLower(m[1])
				values[k], sources[k] = m[2], f
			} else if strings.Contains(strings.ToLower(line), "apt::periodic") {
				return updates(HardeningUnknown, ReasonUnparsed, f)
			}
		}
	}
	off := func(v string) bool { return v == "" || v == "0" }
	for _, k := range []string{"unattended-upgrade", "update-package-lists"} {
		if off(values[k]) {
			return updates(HardeningFail, ReasonDisabled, sources[k])
		}
	}
	if v, set := values["enable"]; set && v == "0" {
		return updates(HardeningFail, ReasonDisabled, sources["enable"])
	}
	for _, t := range []string{"apt-daily.timer", "apt-daily-upgrade.timer"} {
		switch h.timerState(t) {
		case "masked":
			return updates(HardeningFail, ReasonDisabled, t)
		case "":
			return updates(HardeningUnknown, ReasonTimerUnproven, t)
		}
	}
	if !securityOrigin {
		return updates(HardeningUnknown, ReasonOriginsUnproven, "")
	}
	return updates(HardeningPass, ReasonEnabled, sources["unattended-upgrade"])
}

const dnfConfig = "/etc/dnf/automatic.conf"

func (h hostFiles) dnfCheck(distro string) HardeningCheck {
	text, err := h.read(dnfConfig)
	if errors.Is(err, fs.ErrNotExist) {
		// Newer Fedora releases keep this elsewhere, so absence proves nothing there.
		if distro == "fedora" {
			return updates(HardeningUnknown, ReasonNotFound, "")
		}
		return updates(HardeningFail, ReasonNotInstalled, "")
	}
	if err != nil {
		return updates(HardeningUnknown, readFailureReason(err), dnfConfig)
	}
	values := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(k, "#") {
			values[strings.TrimSpace(k)] = strings.ToLower(strings.TrimSpace(v))
		}
	}
	if t := values["upgrade_type"]; t != "" && t != "default" && t != "security" {
		return updates(HardeningUnknown, ReasonUnparsed, dnfConfig)
	}
	install := h.timerState("dnf-automatic-install.timer")
	plain := h.timerState("dnf-automatic.timer")
	applies := values["apply_updates"] == "yes" || values["apply_updates"] == "true" || values["apply_updates"] == "1"
	switch {
	case install == "enabled" || (plain == "enabled" && applies):
		return updates(HardeningPass, ReasonEnabled, dnfConfig)
	case plain == "enabled" || install == "masked":
		return updates(HardeningFail, ReasonDisabled, dnfConfig)
	}
	return updates(HardeningUnknown, ReasonTimerUnproven, dnfConfig)
}
