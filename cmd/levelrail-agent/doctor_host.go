package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/nodepreflight"
)

// Local-only checks for a Windows node, judged where they are measured: the
// control plane never sees these facts, so they live in the agent doctor.
const (
	checkEngineMode = "engine_mode"
	checkSleep      = "sleep"
)

// judgeEngineMode needs Linux containers: Docker Desktop in Windows
// containers mode cannot run the Linux images apps are built as.
func judgeEngineMode(osType string, err error) nodepreflight.Check {
	switch {
	case err != nil:
		return nodepreflight.Check{ID: checkEngineMode, Status: nodepreflight.StatusUnknown, Detail: "could not ask Docker for its container mode: " + err.Error()}
	case osType == "linux":
		return nodepreflight.Check{ID: checkEngineMode, Status: nodepreflight.StatusPass, Detail: "Docker runs Linux containers"}
	}
	return nodepreflight.Check{
		ID: checkEngineMode, Status: nodepreflight.StatusFail,
		Detail:     fmt.Sprintf("Docker runs %q containers, but apps are Linux images", osType),
		Fix:        "Switch Docker Desktop to Linux containers (tray icon menu).",
		FixCommand: `& "$Env:ProgramFiles\Docker\Docker\DockerCli.exe" -SwitchLinuxEngine`,
	}
}

// judgeSleep warns when the machine sleeps on mains power: a sleeping node
// drops its session and, after the grace period, its apps are moved away.
func judgeSleep(acIdle time.Duration, known bool) nodepreflight.Check {
	switch {
	case !known:
		return nodepreflight.Check{ID: checkSleep, Status: nodepreflight.StatusUnknown, Detail: "could not read the power plan's sleep setting"}
	case acIdle == 0:
		return nodepreflight.Check{ID: checkSleep, Status: nodepreflight.StatusPass, Detail: "this machine never sleeps on mains power"}
	}
	return nodepreflight.Check{
		ID: checkSleep, Status: nodepreflight.StatusWarn,
		Detail:     fmt.Sprintf("this machine sleeps after %s idle on mains power, which takes the node and its apps offline", acIdle),
		Fix:        "Turn off sleep on mains power for a machine that hosts apps.",
		FixCommand: "powercfg -change -standby-timeout-ac 0",
	}
}

// parseACStandby reads "Current AC Power Setting Index: 0x..." (seconds) from
// powercfg -query output; other display languages report unknown.
func parseACStandby(out string) (time.Duration, bool) {
	for _, line := range strings.Split(out, "\n") {
		_, hex, ok := strings.Cut(line, "AC Power Setting Index:")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(hex), "0x"), 16, 32)
		if err != nil {
			return 0, false
		}
		return time.Duration(n) * time.Second, true
	}
	return 0, false
}
