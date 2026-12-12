package runtimesettings

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

// Registered keys for project restore points.
const (
	KeyProjectRestorePointsMax        = "projects.restore_points_max"
	KeyProjectRestorePointTimeoutSec  = "projects.restore_point_timeout_seconds"
	KeyProjectRestorePointPollSeconds = "projects.restore_point_poll_seconds"

	KeyProjectRestoreSchedules        = "projects.restore_schedules"
	KeyProjectRestoreScheduleTickSec  = "projects.restore_schedule_tick_seconds"
	KeyProjectRestoreScheduleMinMins  = "projects.restore_schedule_min_interval_minutes"
	KeyProjectRestoreScheduleParallel = "projects.restore_schedule_parallel"
)

func init() {
	// ref: 50921ce67172
	registerLimit(Definition{
		Key: KeyProjectRestorePointsMax, Category: CategoryObservability, Default: "10", Env: "LEVELRAIL_PROJECT_RESTORE_POINTS_MAX", Apply: ApplyLive,
		Title:       "Restore points kept per project",
		Description: "Most restore points one project keeps; creating one more drops the oldest and releases the backups it held. From 1 to 100. The next create uses a changed value.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyProjectRestorePointTimeoutSec, Category: CategoryObservability, Default: "3600", Env: "LEVELRAIL_PROJECT_RESTORE_POINT_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Restore point time limit",
		Description: "Seconds one restore point create or restore may run before it is marked failed. From 60 to 86400. The next run uses a changed value.",
	}, 60, 86400)
	registerLimit(Definition{
		Key: KeyProjectRestorePointPollSeconds, Category: CategoryObservability, Default: "3", Apply: ApplyLive,
		Title:       "Restore point progress check interval",
		Description: "Seconds between checks of a running backup or restore while a restore point is created or restored. From 1 to 60. The next run uses a changed value.",
	}, 1, 60)
	Register(Definition{
		Key: KeyProjectRestoreSchedules, Category: CategoryObservability, Kind: KindString, Default: "{}", Apply: ApplyLive, CheckValue: checkRestoreSchedules,
		Title:       "Scheduled project restore points",
		Description: "JSON object of project id to enabled, cron and keep. Set it with levelrail-cli projects restore-schedule or the project page, not by hand. The next check uses a changed value.",
	})
	registerLimit(Definition{
		Key: KeyProjectRestoreScheduleTickSec, Category: CategoryObservability, Default: "60", Apply: ApplyLive,
		Title:       "Restore schedule check interval",
		Description: "Seconds between looks for a scheduled restore point that is due. From 10 to 3600. The next check uses a changed value.",
	}, 10, 3600)
	registerLimit(Definition{
		Key: KeyProjectRestoreScheduleMinMins, Category: CategoryObservability, Default: "60", Apply: ApplyLive,
		Title:       "Restore schedule shortest interval",
		Description: "Minutes a schedule must leave between two scheduled restore points. From 1 to 1440. Applies when a schedule is saved and on every run.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyProjectRestoreScheduleParallel, Category: CategoryObservability, Default: "2", Apply: ApplyLive,
		Title:       "Restore schedule parallel captures",
		Description: "Most scheduled restore points captured at the same time. From 1 to 16. The next check uses a changed value.",
	}, 1, 16)
}

// checkRestoreSchedules keeps a hand-set value to real crons and a keep that cannot empty a project.
func checkRestoreSchedules(canonical string) error {
	if strings.TrimSpace(canonical) == "" {
		return nil
	}
	var book map[string]struct {
		Cron string `json:"cron"`
		Keep int    `json:"keep"`
	}
	if err := json.Unmarshal([]byte(canonical), &book); err != nil {
		return fmt.Errorf("value must be a JSON object of project id to schedule")
	}
	for id, s := range book {
		if err := cronexpr.Validate(s.Cron, time.UTC, time.Now()); err != nil {
			return fmt.Errorf("project %s: cron: %w", id, err)
		}
		if s.Keep < 1 || s.Keep > 100 {
			return fmt.Errorf("project %s: keep must be from 1 to 100", id)
		}
	}
	return nil
}
