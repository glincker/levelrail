package main

import (
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

// throughputFlags holds the disk and network limit flags of "apps scale".
type throughputFlags struct {
	ioRead, ioWrite string
	netMbit         int64
}

func (t throughputFlags) any() bool {
	return t.ioRead != "" || t.ioWrite != "" || t.netMbit != 0
}

// apply writes the set limits onto res; a value of 0 or "0" clears that limit.
func (t throughputFlags) apply(res *serviceResources) error {
	if t.netMbit < 0 {
		return newValidationError("--net-mbit must not be negative")
	}
	if t.ioRead != "" {
		n, err := parseOptionalMemory(t.ioRead)
		if err != nil {
			return newValidationError("--io-read: %v", err)
		}
		res.IOReadBps = n
	}
	if t.ioWrite != "" {
		n, err := parseOptionalMemory(t.ioWrite)
		if err != nil {
			return newValidationError("--io-write: %v", err)
		}
		res.IOWriteBps = n
	}
	if t.netMbit != 0 {
		res.NetMbit = t.netMbit
	}
	return nil
}

// applyReadOnlyRoot sets the per app read-only root choice; "inherit" drops it so the server default applies.
func applyReadOnlyRoot(res *serviceResources, v string) error {
	switch v {
	case "":
	case "on", "off":
		on := v == "on"
		res.ReadOnlyRootfs = &on
	case "inherit":
		res.ReadOnlyRootfs = nil
	default:
		return newValidationError("--read-only-root must be on, off or inherit, got %q", v)
	}
	return nil
}

// parseGPUFlag reads "off", "all" or a count; "" and "off" both yield no request.
func parseGPUFlag(v string) (*apiclient.ServiceGPU, error) {
	switch v {
	case "", "off":
		return nil, nil
	case "all":
		return &apiclient.ServiceGPU{Count: -1}, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return nil, newValidationError("--gpu must be off, all or a count of at least 1, got %q", v)
	}
	return &apiclient.ServiceGPU{Count: n}, nil
}
