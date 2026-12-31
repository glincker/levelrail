// Package osupdates reads the security update state of the guest. It changes nothing.
package osupdates

import (
	"slices"
	"strings"
)

// Commands run in the guest, one per Parse argument.
var (
	SimulateCommand = []string{"apt-get", "-s", "-o", "Debug::NoLocking=true", "upgrade"}
	AutoCommand     = []string{"apt-config", "dump", "APT::Periodic::Unattended-Upgrade"}
	RebootCommand   = []string{"sh", "-c", "test -e /var/run/reboot-required && echo yes || echo no"}
)

// Status is what `vm os-updates status` shows.
type Status struct {
	Security     []string `json:"security_updates"`
	Automatic    bool     `json:"automatic"`
	RestartNeed  bool     `json:"restart_needed"`
	RestartsApps bool     `json:"apps_restart_on_apply"`
}

// Parse reads the three command outputs.
func Parse(simulate, auto, reboot []byte) Status {
	// ref: e51acd215284
	s := Status{Security: []string{}, RestartNeed: strings.TrimSpace(string(reboot)) == "yes"}
	_, value, _ := strings.Cut(string(auto), `"`)
	value, _, _ = strings.Cut(value, `"`)
	s.Automatic = value != "" && value != "0"
	for _, line := range strings.Split(string(simulate), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "Inst" || !strings.Contains(line, "-security") {
			continue
		}
		s.Security = append(s.Security, f[1])
		if slices.Contains([]string{"docker.io", "containerd", "runc"}, f[1]) {
			s.RestartsApps = true
		}
	}
	return s
}
