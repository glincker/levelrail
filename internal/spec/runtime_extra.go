package spec

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

// LogOptions bounds the container's own log files. The driver stays one the platform can read.
type LogOptions struct {
	Driver   string `yaml:"driver,omitempty" json:"driver,omitempty"`
	MaxSize  string `yaml:"max_size,omitempty" json:"max_size,omitempty"`
	MaxFiles int    `yaml:"max_files,omitempty" json:"max_files,omitempty"`
}

// minMemoryReservationBytes is the smallest value Docker accepts.
const minMemoryReservationBytes = 6 << 20

// maxCPUSharesWeight is Docker's default weight: an app may yield CPU under
// contention but not take more than an unweighted neighbour.
const maxCPUSharesWeight = 1024

var stopSignalPattern = regexp.MustCompile(`^((SIG)?[A-Z][A-Z0-9+]{1,9}|[1-9][0-9]?)$`)

// MaxSizeBytes returns the validated log file size, or 0 when unset.
func (l *LogOptions) MaxSizeBytes() int64 {
	// ref: 944c8e66c7f6
	if l == nil || l.MaxSize == "" {
		return 0
	}
	n, _ := ParseByteSize(l.MaxSize, math.MaxInt64)
	return n
}

// MemoryReservationBytes returns the validated soft memory floor, or 0 when unset.
func (r *RuntimeOptions) MemoryReservationBytes() int64 {
	if r == nil || r.MemoryReservation == "" {
		return 0
	}
	n, _ := ParseByteSize(r.MemoryReservation, math.MaxInt64)
	return n
}

func (r *RuntimeOptions) validateStopSignal() error {
	if r.StopSignal != "" && !stopSignalPattern.MatchString(r.StopSignal) {
		return fmt.Errorf("runtime.stop_signal: expected a signal such as SIGINT or a number")
	}
	return nil
}

func (r *RuntimeOptions) validateLogging() error {
	l := r.Logging
	if l == nil {
		return nil
	}
	if l.Driver != "" && l.Driver != "json-file" && l.Driver != "local" {
		return fmt.Errorf("runtime.logging.driver: only json-file and local can be read by the platform")
	}
	if l.MaxSize != "" {
		if _, err := ParseByteSize(l.MaxSize, math.MaxInt64); err != nil {
			return fmt.Errorf("runtime.logging.max_size: %w", err)
		}
	}
	if l.MaxFiles < 0 {
		return fmt.Errorf("runtime.logging.max_files: must be positive")
	}
	return nil
}

func (r *RuntimeOptions) validateReservations() error {
	if r.MemoryReservation != "" {
		n, err := ParseByteSize(r.MemoryReservation, math.MaxInt64)
		if err != nil || n < minMemoryReservationBytes {
			return fmt.Errorf("runtime.mem_reservation: must be a size of at least 6m")
		}
	}
	if r.CPUShares != 0 && (r.CPUShares < 2 || r.CPUShares > maxCPUSharesWeight) {
		return fmt.Errorf("runtime.cpu_shares: between 2 and %d", maxCPUSharesWeight)
	}
	return nil
}

func (r *RuntimeOptions) addExtraComposeKeys(out map[string]any) {
	if r.StopSignal != "" {
		out["stop_signal"] = r.StopSignal
	}
	if r.TTY {
		out["tty"] = true
	}
	if r.StdinOpen {
		out["stdin_open"] = true
	}
	if l := r.Logging; l != nil {
		opts := map[string]string{}
		if l.MaxSize != "" {
			opts["max-size"] = l.MaxSize
		}
		if l.MaxFiles > 0 {
			opts["max-file"] = strconv.Itoa(l.MaxFiles)
		}
		logging := map[string]any{"options": opts}
		if l.Driver != "" {
			logging["driver"] = l.Driver
		}
		out["logging"] = logging
	}
	if r.MemoryReservation != "" {
		out["mem_reservation"] = r.MemoryReservation
	}
	if r.CPUShares > 0 {
		out["cpu_shares"] = r.CPUShares
	}
}
