package cleanup

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Targets for the history no rule covered. They start in preview like every new target.
const (
	TargetFailedCalls       = "data.failed_calls"
	TargetBuildQueueHistory = "data.build_queue_history"
	TargetRunHistory        = "data.run_history"
	TargetUsedLinks         = "auth.used_links"
	TargetTeamActivity      = "data.team_activity"
)

func historyDefs() []retentionDef {
	// ref: 0ef0d8e5bab0
	return []retentionDef{
		{TargetFailedCalls, "Failed function calls",
			"Calls that were given up on, with their stored input. A deleted call can no longer be replayed. The newest failed call of each function is kept.",
			runtimesettings.KeyFailedCallDays, CategoryData,
			[]store.RetentionTable{store.RetentionFailedCalls}, nil},
		{TargetBuildQueueHistory, "Build queue changes",
			"Who paused, drained or resumed the build queue. The newest change is kept.",
			runtimesettings.KeyBuildQueueHistoryDays, CategoryData,
			[]store.RetentionTable{store.RetentionBuildQueueEvents}, nil},
		{TargetRunHistory, "Automation run history",
			"Log archive, provider sync, domain automation, fix and server recovery runs, closed forge deployments and summaries of deleted deploys. Running and newest rows are kept. An older domain run can no longer be undone.",
			runtimesettings.KeyRunHistoryDays, CategoryData,
			[]store.RetentionTable{store.RetentionLogArchiveRuns, store.RetentionHubSyncRuns, store.RetentionDomainRuns,
				store.RetentionForgeDeployments, store.RetentionFixitAttempts, store.RetentionDeploySummaries,
				store.RetentionRehydrateRuns}, nil},
		{TargetUsedLinks, "Used sign-in links",
			"Used, revoked or expired one-time sign-in links and activity rows of sessions that no longer exist. Open links are kept.",
			runtimesettings.KeyUsedLinkDays, CategoryAuth,
			[]store.RetentionTable{store.RetentionLoginLinks, store.RetentionSessionLinks, store.RetentionSessionActivity}, nil},
		{TargetTeamActivity, "Team activity and ended silences",
			"Team activity entries and alert silences that have ended. Silences still in force or with no end are kept. The audit log is not touched.",
			runtimesettings.KeyTeamActivityDays, CategoryData,
			[]store.RetentionTable{store.RetentionTeamEvents, store.RetentionSilences}, nil},
	}
}

// historyTargets is ageTarget with the delete batch read from a live runtime setting.
func historyTargets(d BuiltinDeps) []Target {
	var out []Target
	for _, def := range historyDefs() {
		m := baseMeta(def.id, def.cat, def.title, def.desc, def.policy)
		m.Origin = OriginNew
		t := ageTarget(d, m, def.tables)
		tables := def.tables
		t.del = func(ctx context.Context, cutoff time.Time, _ int) (int64, error) {
			batch := 0
			if d.Settings != nil {
				batch = d.Settings.Int(ctx, runtimesettings.KeyHistoryDeleteBatch)
			}
			var total int64
			for _, table := range tables {
				n, err := d.Retention.RetentionDeleteOlder(ctx, table, cutoff, batch)
				total += n
				if err != nil {
					return total, err
				}
			}
			return total, nil
		}
		out = append(out, t)
	}
	return out
}

// HistoryTables lists the tables of the history rules.
func HistoryTables() []store.RetentionTable {
	var out []store.RetentionTable
	for _, def := range historyDefs() {
		out = append(out, def.tables...)
	}
	return out
}

// HistoryTargetOf names the rule that cleans a history table, or "".
func HistoryTargetOf(table string) string {
	for _, def := range historyDefs() {
		for _, t := range def.tables {
			if string(t) == table {
				return def.id
			}
		}
	}
	return ""
}

// IsHistoryTarget reports whether id is one of the history rules.
func IsHistoryTarget(id string) bool {
	for _, def := range historyDefs() {
		if def.id == id {
			return true
		}
	}
	return false
}

// Policy reports a target's mode and retention days without measuring it.
func (c *Center) Policy(ctx context.Context, id string) (Mode, int, bool) {
	t, ok := c.cfg.Registry.Get(id)
	if !ok {
		return ModeOff, 0, false
	}
	m := t.Meta()
	return c.ModeOf(ctx, m), c.cfg.Settings.Int(ctx, m.PolicySetting), true
}
