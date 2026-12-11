package setupguide

import (
	"slices"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// modeFirst lists the steps a mode asks for first; the rest keep catalog order. Hybrid has none.
var modeFirst = map[string][]StepID{
	runtimesettings.ModeServer:   {StepFirstApp, StepAppDomain, StepTLS, StepPublicAddress, StepSecureAdmin, StepBackupTarget, StepFirstBackup},
	runtimesettings.ModeHome:     {StepFirstApp, StepBackupTarget, StepFirstBackup, StepNotifications},
	runtimesettings.ModeComputer: {StepFirstApp, StepFirstDatabase, StepGitProvider},
}

// A local-only instance has no public address to set up.
var needsPublicAddress = []StepID{StepPublicAddress, StepAppDomain, StepDNS, StepTLS}

func outsideMode(mode string, id StepID) bool {
	// ref: 677c9b2f794e
	return runtimesettings.LocalOnlyMode(mode) && slices.Contains(needsPublicAddress, id)
}

func orderForMode(steps []Step, mode string) []Step {
	first := modeFirst[runtimesettings.NormalizeUsageMode(mode)]
	rank := func(s Step) int {
		if i := slices.Index(first, s.ID); i >= 0 {
			return i
		}
		return len(first)
	}
	slices.SortStableFunc(steps, func(a, b Step) int { return rank(a) - rank(b) })
	return steps
}
