package dokkussh

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/lazyre"
)

// unitRe is the only unit name shape that reaches a command line.
var unitRe = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,120}\.service$`)

// probes are the fixed read-only commands of the process scan.
var probes = map[string]string{
	"pm2":   "pm2 jlist",
	"units": "systemctl list-units --type=service --state=running --no-legend --plain",
	"ports": "ss -ltnpH",
}

const unitProbe = "systemctl show --property=Id,ExecStart,WorkingDirectory,MainPID,Environment -- "

// RunProbe runs one fixed read-only command; "unit" needs a unit name.
func (r *Runner) RunProbe(ctx context.Context, probe, unit string) ([]byte, error) {
	// ref: 62c168ee26ff
	line, ok := probes[probe]
	if probe == "unit" && unitRe.MatchString(unit) {
		line, ok = unitProbe+"'"+unit+"'", true
	}
	if !ok {
		return nil, fmt.Errorf("%w: unknown probe", ErrNotAllowed)
	}
	return r.run(ctx, "scan "+probe, line)
}
