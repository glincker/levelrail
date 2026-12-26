package fixit

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/hostswap"
)

// SwapFixID is the fix that creates a swapfile on the control plane host.
const SwapFixID = "host.swap.create"

const (
	swapCheckID = "host_swap"
	swapMiB     = int64(1) << 20
)

// SwapDeps reads the host, plans the swapfile and applies it.
type SwapDeps struct {
	Host func() HostEnv
	// Needed is true while the swap check warns.
	Needed func() bool
	Plan   func(ctx context.Context) (hostswap.Plan, error)
	Apply  func(ctx context.Context, p hostswap.Plan) error
	// Command is what to run on the host where the server cannot do it.
	Command string
}

func (d SwapDeps) blocked() string {
	// ref: db833268fda2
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

func (d SwapDeps) detect(ctx context.Context) (Applicability, error) {
	a := Applicability{Failing: d.Needed(), Changes: []Change{}, Detail: "swap is configured or not needed", Signature: "ok"}
	if !a.Failing {
		return a, nil
	}
	a.Detail, a.Signature = "no swap on this host", "no-swap"
	if why := d.blocked(); why != "" {
		a.Kind, a.Reason, a.Command = KindGuided, why, d.Command
		return a, nil
	}
	p, err := d.Plan(ctx)
	if err != nil {
		// A refusal (existing swap, low disk) is for a person to sort out.
		a.Kind, a.Reason, a.Signature = KindManual, err.Error(), "refused"
		return a, nil
	}
	size := int64(p.SizeMB) * swapMiB
	a.Targets = 1
	a.Changes = []Change{
		{Label: "Create " + p.Path, Detail: fmt.Sprintf("%d MiB of disk, readable by root only", p.SizeMB), Bytes: size},
		{Label: "Turn swap on", Detail: "no restart is needed"},
		{Label: "Keep it after a reboot", Detail: "one line added to " + hostswap.FstabPath},
		{Label: "To undo", Detail: fmt.Sprintf("swapoff %s, delete its line from %s, then rm %s", p.Path, hostswap.FstabPath, p.Path)},
	}
	return a, nil
}

// SwapFix creates a swapfile when the control plane is root under systemd, else shows the command.
func SwapFix(d SwapDeps) Fix {
	return Fix{
		ID: SwapFixID, CheckID: swapCheckID, Subject: "host", Kind: KindAuto,
		Title: "Add a swap file",
		Why:   "Without swap a memory spike makes the kernel kill processes, including the control plane.",
		Risk:  RiskSafe, Reversible: true, NoStanding: true, Needs: "root",
		Detect: d.detect,
		Run: func(ctx context.Context, _ Input) error {
			if d.blocked() != "" {
				return ErrCannotFixHere
			}
			p, err := d.Plan(ctx)
			if err != nil {
				return errors.Join(ErrCannotFixHere, err)
			}
			if err := d.Apply(ctx, p); err != nil {
				return fmt.Errorf("add the swap file: %w", err)
			}
			return nil
		},
	}
}
