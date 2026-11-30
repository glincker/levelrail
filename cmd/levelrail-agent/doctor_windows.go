//go:build windows

package main

import (
	"context"
	"os/exec"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

func hostDoctorChecks(ctx context.Context, client *docker.Client) []nodepreflight.Check {
	osType, err := client.EngineOSType(ctx)
	checks := []nodepreflight.Check{judgeEngineMode(osType, err)}
	out, err := exec.CommandContext(ctx, "powercfg", "-query", "SCHEME_CURRENT", "SUB_SLEEP", "STANDBYIDLE").Output()
	if err != nil {
		return append(checks, judgeSleep(0, false))
	}
	idle, known := parseACStandby(string(out))
	return append(checks, judgeSleep(idle, known))
}
