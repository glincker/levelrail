// Package logargs builds the guest journalctl command. Every value comes from a fixed list or is
// parsed here, so no user text reaches the guest.
package logargs

import (
	"fmt"
	"strconv"
	"time"
)

// Options mirror the `vm logs` flags.
type Options struct {
	Unit       string // "server" (default) or "engine"
	ServerUnit string // the guest's unit name for the server
	Lines      int
	Since      string // a Go duration such as 10m
	Errors     bool
	Follow     bool
}

// Command returns the argv to run in the guest.
func Command(o Options, now time.Time) ([]string, error) {
	// ref: 494c9922aaf6
	var unit string
	switch o.Unit {
	case "", "server":
		unit = o.ServerUnit
	case "engine":
		unit = "docker"
	default:
		return nil, fmt.Errorf("--unit must be server or engine, not %q", o.Unit)
	}
	if o.Lines < 0 {
		return nil, fmt.Errorf("--lines must not be negative")
	}
	argv := []string{"sudo", "journalctl", "-u", unit, "-n", strconv.Itoa(o.Lines), "--no-pager"}
	if o.Since != "" {
		d, err := time.ParseDuration(o.Since)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("--since %q is not a positive duration such as 10m", o.Since)
		}
		// The epoch form does not depend on the guest's time zone.
		argv = append(argv, "--since", "@"+strconv.FormatInt(now.Add(-d).Unix(), 10))
	}
	if o.Errors {
		argv = append(argv, "-p", "err")
	}
	if o.Follow {
		argv = append(argv, "-f")
	}
	return argv, nil
}
