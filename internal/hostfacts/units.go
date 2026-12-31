// Package hostfacts reads the host facts people check after a crash: failed system services, the connection tracking table and zombie processes.
package hostfacts

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostactions"
)

const unitsTimeout = 5 * time.Second

// unitName limits names to what systemd allows, so a name is safe inside a suggested command.
var unitName = regexp.MustCompile(`^[A-Za-z0-9:_.@\\-]+$`)

// FailedUnit is one system service in the failed state.
type FailedUnit struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Command     string `json:"command"`
}

// Units is the failed service report. Supported is false in a container or without systemd.
type Units struct {
	Supported bool         `json:"supported"`
	Note      string       `json:"note,omitempty"`
	Failed    []FailedUnit `json:"failed"`
}

// InContainer reports whether this process runs inside a container.
func InContainer() bool {
	// ref: 76bed11df865
	for _, p := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// FailedUnits asks systemd which services failed. The command and its arguments are fixed.
func FailedUnits(ctx context.Context) Units {
	out := Units{Failed: []FailedUnit{}}
	if runtime.GOOS != "linux" || InContainer() {
		out.Note = "system services are read only on a Linux host outside a container"
		return out
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		out.Note = "systemd is not running here"
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, unitsTimeout)
	defer cancel()
	raw, err := hostactions.System{}.Run(ctx, "/usr/bin/systemctl", "list-units", "--state=failed", "--plain", "--no-legend", "--full", "--no-pager")
	if err != nil {
		out.Note = "systemctl could not list failed services"
		return out
	}
	out.Supported = true
	out.Failed = ParseFailedUnits(raw)
	return out
}

// ParseFailedUnits reads plain list-units rows: unit, load, active, sub, description.
func ParseFailedUnits(text string) []FailedUnit {
	out := []FailedUnit{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !unitName.MatchString(f[0]) || strings.HasPrefix(f[0], "-") {
			continue
		}
		out = append(out, FailedUnit{
			Name: f[0], Description: strings.Join(f[4:], " "),
			Command: fmt.Sprintf("systemctl status '%[1]s'; journalctl -u '%[1]s' -n 50 --no-pager", f[0]),
		})
	}
	return out
}
