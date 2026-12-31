// Package speedcheck compares a few small timed jobs on the Mac and in the VM.
package speedcheck

import (
	"context"
	"fmt"
	"time"
)

// Kind is one job.
type Kind string

// Kinds.
const (
	Write    Kind = "small file writes"
	Lookup   Kind = "name lookup"
	Download Kind = "download"
)

// Probe runs one job on one side and returns how long it took. It removes its own files.
type Probe func(ctx context.Context) (time.Duration, error)

// Job is the same work on both sides.
type Job struct {
	Kind    Kind
	Mac, VM Probe
}

// Result is one job's timing. Slow is "mac", "vm" or empty.
type Result struct {
	Kind  Kind          `json:"kind"`
	Mac   time.Duration `json:"mac_ns"`
	VM    time.Duration `json:"vm_ns"`
	Slow  string        `json:"slow_side,omitempty"`
	Error string        `json:"error,omitempty"`
}

// Limits come from env in the caller.
type Limits struct {
	Ratio   float64       // how many times slower counts
	Floor   time.Duration // shorter jobs are noise
	Timeout time.Duration
}

// Run times every job. A failed or timed out probe is reported and the rest still run.
func Run(ctx context.Context, jobs []Job, l Limits) []Result {
	// ref: 47b97dee3a2c
	var out []Result
	for _, j := range jobs {
		r := Result{Kind: j.Kind}
		for _, side := range []struct {
			name  string
			probe Probe
			into  *time.Duration
		}{{"Mac", j.Mac, &r.Mac}, {"VM", j.VM, &r.VM}} {
			sctx, cancel := context.WithTimeout(ctx, l.Timeout)
			d, err := side.probe(sctx)
			cancel()
			if err != nil {
				r.Error = fmt.Sprintf("%s: %v", side.name, err)
				break
			}
			*side.into = d
		}
		// The VM's lookup also pays for starting a program, so its time gives no verdict.
		if r.Error == "" && j.Kind != Lookup {
			r.Slow = slow(r.Mac, r.VM, l)
		}
		out = append(out, r)
	}
	return out
}

func slow(mac, vm time.Duration, l Limits) string {
	switch {
	case vm >= l.Floor && float64(vm) > float64(mac)*l.Ratio:
		return "vm"
	case mac >= l.Floor && float64(mac) > float64(vm)*l.Ratio:
		return "mac"
	}
	return ""
}

// WriteCommand writes count small files in the guest and removes them, also when interrupted.
func WriteCommand(count int) []string {
	const script = `d=$(mktemp -d) || exit 1; trap 'rm -rf "$d"' EXIT INT TERM; i=0; while [ $i -lt "$1" ]; do echo x >"$d/$i" || exit 1; i=$((i+1)); done; sync`
	return []string{"sh", "-c", script, "sh", fmt.Sprint(count)}
}
