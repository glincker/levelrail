package runtimesettings

import (
	"context"
	"time"
)

// Setting keys for refreshing branches on a schedule. Env names only seed the defaults.
const (
	KeyBranchRefreshMinInterval   = "branches.refresh_min_interval"
	KeyBranchRefreshLateWindow    = "branches.refresh_late_window"
	KeyBranchRefreshCheckInterval = "branches.refresh_check_interval"
	KeyBranchRefreshMaxConcurrent = "branches.refresh_max_concurrent"
	KeyBranchRefreshRunsKept      = "branches.refresh_runs_kept"
)

// BranchRefreshLimits bounds branch refreshes.
type BranchRefreshLimits struct {
	MinInterval   time.Duration
	LateWindow    time.Duration
	CheckInterval time.Duration
	MaxConcurrent int
	RunsKept      int
}

func init() {
	// ref: 410528fe156e
	d := func(key, env, def, title, desc string, lo, hi time.Duration) {
		Register(Definition{Key: key, Category: CategoryDeploys, Kind: KindDuration, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(lo, hi), EnvConvert: branchEnvConvert(durationRangeCheck(lo, hi)), Title: title, Description: desc})
	}
	n := func(key, env, def, title, desc string, lo, hi int) {
		Register(Definition{Key: key, Category: CategoryDeploys, Kind: KindInt, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: intRangeCheck(lo, hi), EnvConvert: branchEnvConvert(intRangeCheck(lo, hi)), Title: title, Description: desc})
	}
	d(KeyBranchRefreshMinInterval, "APP_BRANCHES_REFRESH_MIN_INTERVAL", "1h", "Branch refresh: shortest interval", "Shortest time between two scheduled refreshes of a branch, from 5m to 720h. Existing schedules keep theirs.", 5*time.Minute, 30*24*time.Hour)
	d(KeyBranchRefreshLateWindow, "APP_BRANCHES_REFRESH_LATE_WINDOW", "1h", "Branch refresh: late window", "How late a refresh may still start, for example after a restart, from 1m to 24h. Later than this the run is recorded as missed.", time.Minute, 24*time.Hour)
	d(KeyBranchRefreshCheckInterval, "APP_BRANCHES_REFRESH_CHECK_INTERVAL", "30s", "Branch refresh: check interval", "How often due refreshes are looked for, from 1s to 5m.", time.Second, 5*time.Minute)
	n(KeyBranchRefreshMaxConcurrent, "APP_BRANCHES_REFRESH_MAX_CONCURRENT", "1", "Branch refresh: refreshes at once", "Most branch refreshes running at the same time; the rest wait for the next check.", 1, 20)
	n(KeyBranchRefreshRunsKept, "APP_BRANCHES_REFRESH_RUNS_KEPT", "20", "Branch refresh: runs kept", "Finished refresh runs kept for each branch.", 1, 500)
}

// BranchRefreshLimits returns the live bounds of branch refreshes.
func (s *Service) BranchRefreshLimits(ctx context.Context) BranchRefreshLimits {
	return BranchRefreshLimits{
		MinInterval:   s.Duration(ctx, KeyBranchRefreshMinInterval),
		LateWindow:    s.Duration(ctx, KeyBranchRefreshLateWindow),
		CheckInterval: s.Duration(ctx, KeyBranchRefreshCheckInterval),
		MaxConcurrent: s.Int(ctx, KeyBranchRefreshMaxConcurrent),
		RunsKept:      s.Int(ctx, KeyBranchRefreshRunsKept),
	}
}
