package platformimport

import (
	"context"
	"errors"
	"fmt"
)

// maxScannedUnits bounds the per unit reads on a busy host.
const maxScannedUnits = 100

// HostProbe runs one fixed read-only command on the old host.
type HostProbe interface {
	RunProbe(ctx context.Context, probe, unit string) ([]byte, error)
}

// ProcessPlan is what a host runs outside containers. Nothing on the host is changed.
type ProcessPlan struct {
	Processes []HostProcess `json:"processes"`
	Notes     []string      `json:"notes"`
}

// DiscoverProcesses lists PM2 and systemd apps. A missing manager is a note, not a failure.
func DiscoverProcesses(ctx context.Context, p HostProbe) (ProcessPlan, error) {
	// ref: 6f856a1b9e6d
	plan := ProcessPlan{Processes: []HostProcess{}, Notes: []string{}}
	raw, pmErr := p.RunProbe(ctx, "pm2", "")
	if pmErr != nil {
		plan.Notes = append(plan.Notes, "PM2 was not found for this login")
	} else {
		procs, err := ParsePM2(raw)
		if err != nil {
			return plan, err
		}
		plan.Processes = append(plan.Processes, procs...)
	}
	list, unitErr := p.RunProbe(ctx, "units", "")
	if unitErr != nil {
		if pmErr != nil {
			return plan, fmt.Errorf("neither PM2 nor systemd could be read: %w", errors.Join(pmErr, unitErr))
		}
		plan.Notes = append(plan.Notes, "systemd could not be read")
	}
	units := ParseUnitList(list)
	if len(units) > maxScannedUnits {
		plan.Notes = append(plan.Notes, fmt.Sprintf("only the first %d of %d services were read", maxScannedUnits, len(units)))
		units = units[:maxScannedUnits]
	}
	for _, u := range units {
		show, err := p.RunProbe(ctx, "unit", u)
		if err != nil {
			plan.Notes = append(plan.Notes, u+" could not be read")
			continue
		}
		if proc, ok := ParseUnit(show); ok {
			plan.Processes = append(plan.Processes, proc)
		}
	}
	if ports, err := p.RunProbe(ctx, "ports", ""); err == nil {
		ApplyListenPorts(plan.Processes, ports)
	}
	return plan, nil
}
