package fixit

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// SysctlFixID is the fix that raises low kernel limits on the control plane host.
const SysctlFixID = "host.sysctl.raise"

const sysctlCheckID = "host_readiness"

// SysctlChange is one kernel limit to raise, with the command and undo a person would run.
type SysctlChange struct {
	Name          string
	Old, New      int64
	File          string
	Command, Undo string
}

// SysctlDeps reads the host, plans the raises and applies them.
type SysctlDeps struct {
	Host func() HostEnv
	// Plan returns the low settings, with an error when a file blocks writing them.
	Plan  func(ctx context.Context) ([]SysctlChange, error)
	Apply func(changes []SysctlChange) error
}

func (d SysctlDeps) blocked() string {
	// ref: 85f572181f57
	switch h := d.Host(); {
	case h.Mode == RunDocker:
		return "The control plane runs in a container, so run the command on the host."
	case h.Mode != RunSystemd:
		return "The control plane is not running as a systemd service on Linux, so run the command on the host."
	case !h.Root:
		return "The control plane is not running as root, so run the command on the host."
	}
	return ""
}

func (d SysctlDeps) detect(ctx context.Context) (Applicability, error) {
	changes, planErr := d.Plan(ctx)
	a := Applicability{Failing: len(changes) > 0, Changes: []Change{}, Detail: "kernel limits are high enough", Signature: "ok"}
	if !a.Failing {
		return a, nil
	}
	names := make([]string, 0, len(changes))
	cmds := make([]string, 0, len(changes))
	for _, c := range changes {
		names = append(names, c.Name)
		cmds = append(cmds, c.Command)
	}
	a.Signature = strings.Join(names, ",")
	a.Detail = "below the needed value: " + strings.Join(names, ", ")
	if why := d.blocked(); why != "" {
		a.Kind, a.Reason, a.Command = KindGuided, why, strings.Join(cmds, "\n")
		return a, nil
	}
	if planErr != nil {
		a.Kind, a.Reason = KindManual, planErr.Error()
		return a, nil
	}
	a.Targets = len(changes)
	for _, c := range changes {
		a.Changes = append(a.Changes, Change{
			Label:  fmt.Sprintf("Raise %s from %d to %d", c.Name, c.Old, c.New),
			Detail: fmt.Sprintf("kept in %s. To undo: %s", c.File, c.Undo),
		})
	}
	return a, nil
}

// SysctlFix raises low kernel limits when the control plane is root under systemd, else shows the command.
func SysctlFix(d SysctlDeps) Fix {
	return Fix{
		ID: SysctlFixID, CheckID: sysctlCheckID, Subject: "host", Kind: KindAuto,
		Title: "Raise low kernel limits",
		Why:   "Search engines fail to start and file sync apps stop seeing changes when these limits are too low.",
		Risk:  RiskSafe, Reversible: true, NoStanding: true, Needs: "root",
		Detect: d.detect,
		Run: func(ctx context.Context, _ Input) error {
			if d.blocked() != "" {
				return ErrCannotFixHere
			}
			changes, err := d.Plan(ctx)
			if err != nil {
				return errors.Join(ErrCannotFixHere, err)
			}
			if err := d.Apply(changes); err != nil {
				return fmt.Errorf("raise kernel limits: %w", err)
			}
			return nil
		},
	}
}
