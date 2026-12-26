package api

import "github.com/glincker/levelrail/internal/hostpatch"

// The command construction and parsing live in hostpatch, shared with the node agent.
type (
	hostPatchRunner     = hostpatch.Runner
	realHostPatchRunner = hostpatch.SystemRunner
	nodePatchPackage    = hostpatch.Package
)

const (
	patchManagerAPT     = hostpatch.ManagerAPT
	patchManagerDNF     = hostpatch.ManagerDNF
	patchManagerYUM     = hostpatch.ManagerYUM
	aptRebootMarkerPath = hostpatch.AptRebootMarkerPath
	patchBinAptGet      = hostpatch.BinAptGet
	patchBinDNF         = hostpatch.BinDNF
	patchBinSystemdRun  = hostpatch.BinSystemdRun
	patchBinSystemctl   = hostpatch.BinSystemctl
	patchBinJournalctl  = hostpatch.BinJournalctl
	patchBinShutdown    = hostpatch.BinShutdown
)

var (
	errNoPatchManager     = hostpatch.ErrNoManager
	patchPackageName      = hostpatch.PackageName
	patchChildEnv         = hostpatch.ChildEnv
	detectPatchManager    = hostpatch.DetectManager
	simulatePatches       = hostpatch.Simulate
	splitPatchPlan        = hostpatch.SplitPlan
	parseAptSimulation    = hostpatch.ParseAptSimulation
	parseCheckUpdate      = hostpatch.ParseCheckUpdate
	patchPlanFingerprint  = hostpatch.Fingerprint
	patchInstallArgv      = hostpatch.InstallArgv
	patchInstallSimArgv   = hostpatch.InstallSimArgv
	patchSimulationExtras = hostpatch.SimulationExtras
	patchUnitName         = hostpatch.UnitName
	patchStem             = hostpatch.Stem
	patchSystemdRunArgv   = hostpatch.SystemdRunArgv
	maskPatchOutput       = hostpatch.MaskOutput
	lastPatchLines        = hostpatch.LastLines
)

type patchUnitState struct {
	done     bool
	lost     bool
	exitCode int
}

func parsePatchUnitShow(out string) patchUnitState {
	st := hostpatch.ParseUnitShow(out)
	return patchUnitState{done: st.Done, lost: st.Lost, exitCode: st.ExitCode}
}
