package api

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

func init() {
	for _, d := range []struct {
		key, env, def, title, desc string
		lo, hi                     int
	}{
		{scheduledtask.KeySparkMemoryLimitMB, scheduledtask.EnvSparkMemoryLimitMB, "1024", "Spark job memory cap (MB)",
			"Container memory cap for a spark-submit job that sets none. The default fits a small server; the template proof peaked at 616 to 707 MiB.", 256, 262144},
		{scheduledtask.KeySparkDriverMemoryPct, scheduledtask.EnvSparkDriverMemoryPct, "60", "Spark driver heap share (%)",
			"Share of the container cap given to the driver heap; the rest is left for JVM off-heap memory and Python workers.", 10, 90},
		{scheduledtask.KeySparkTimeoutSeconds, scheduledtask.EnvSparkTimeoutSeconds, "3600", "Spark job timeout (seconds)",
			"Run timeout for a spark-submit job that sets none; the run is killed when it passes this.", 1, 604800},
		{scheduledtask.KeySparkBackoffLimit, scheduledtask.EnvSparkBackoffLimit, "0", "Spark one-off job retries",
			"Failed attempts tolerated by a one-off spark-submit job that sets no backoff limit. 0 means no retries.", 0, 20},
		{scheduledtask.KeySparkLogRetentionDays, scheduledtask.EnvSparkLogRetentionDays, "14", "Spark driver log retention (days)",
			"Driver log files of the spark-submit preset older than this are deleted after each run, in the job's log folder only; the newest log is always kept. 0 keeps every log.", 0, 3650},
	} {
		lo, hi := d.lo, d.hi
		runtimesettings.Register(runtimesettings.Definition{
			Key: d.key, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
			Default: d.def, Env: d.env, Apply: runtimesettings.ApplyLive, EnvLoose: true,
			CheckValue:  func(canonical string) error { return checkIntRange(canonical, lo, hi) },
			Title:       d.title,
			Description: d.desc + " Read on every create; the environment variable only seeds the default.",
		})
	}
}

func (rt *Router) sparkDefaults(ctx context.Context) scheduledtask.SparkDefaults {
	return scheduledtask.SparkDefaults{
		MemoryLimitMB:    rt.runtimeSettings.Int(ctx, scheduledtask.KeySparkMemoryLimitMB),
		DriverPercent:    rt.runtimeSettings.Int(ctx, scheduledtask.KeySparkDriverMemoryPct),
		TimeoutSecs:      rt.runtimeSettings.Int(ctx, scheduledtask.KeySparkTimeoutSeconds),
		LogRetentionDays: rt.runtimeSettings.Int(ctx, scheduledtask.KeySparkLogRetentionDays),
	}
}

// applySparkPreset turns a spark preset into a fresh-mode job: the command,
// memory cap and timeout all come from the preset and the live settings.
func (rt *Router) applySparkPreset(ctx context.Context, s *scheduledtask.SparkSubmit, r *scheduledTaskResource) error {
	if s == nil {
		return nil
	}
	if r.Mode != "" && r.Mode != store.ScheduledTaskModeFresh {
		return errors.New("spark jobs run in fresh mode")
	}
	plan, err := s.Plan(r.Name, r.MemoryLimitMB, r.TimeoutSeconds, rt.sparkDefaults(ctx))
	if err != nil {
		return err
	}
	r.Mode, r.Command, r.MemoryLimitMB, r.TimeoutSeconds = store.ScheduledTaskModeFresh, plan.Command, plan.MemoryLimitMB, plan.TimeoutSecs
	return nil
}
