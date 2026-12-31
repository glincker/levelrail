package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// TuningFinding names what is wrong with a rule.
type TuningFinding string

// Findings, from the one that matters most to the least. A rule gets the first that applies.
const (
	FindingTargetGone  TuningFinding = "target_gone"
	FindingAlwaysMuted TuningFinding = "always_muted"
	FindingNoData      TuningFinding = "no_data"
	FindingNoChannel   TuningFinding = "no_channel"
	FindingFlapping    TuningFinding = "flapping"
	FindingNoisy       TuningFinding = "noisy"
)

// appKinds are the kinds whose evaluator reads only the app, or the named task or backup, of the rule.
var appKinds = map[Kind]bool{
	KindThreshold: true, KindCrashloop: true, KindOOMKilled: true, KindAppUnhealthy: true, KindSLOBurn: true,
	KindScheduledTaskFailure: true, KindScheduledTaskMissed: true, KindScheduledTaskRunningLong: true, KindJobFailing: true,
	KindLogPattern: true, KindLogLevelRate: true, KindBackupMissing: true,
	KindDomainHealth: true, KindDomainNotResolving: true, KindDomainTrafficDrop: true,
	KindQueueBacklog: true, KindQueueFailures: true,
}

// WatchesWholeServer reports whether r looks past the app it is filed under. A kind nobody classified counts as one that does.
func WatchesWholeServer(r Rule) bool {
	// ref: 090afabbb736
	if IsDatabaseKind(r.Kind) {
		return r.BackupDatabaseName == ""
	}
	return !appKinds[r.Kind] || r.ResourceID == LogScopeResource
}

// CrashRestart reports whether a restart followed a crash or a memory kill rather than a clean stop.
func CrashRestart(e store.RestartEvent) bool {
	return containerExit{code: e.ExitCode, oom: e.OOMKilled}.crashed()
}

// SteadyMetric reports whether a running app reports metric all the time, so silence means something is off.
func SteadyMetric(metric string) bool {
	switch metric {
	case "cpu_percent", memoryUsageMetric, "network_rx_bytes", "network_tx_bytes", "disk_read_bytes", "disk_write_bytes":
		return true
	default:
		return false
	}
}

// HasDestination reports whether the rule itself names somewhere to notify.
func HasDestination(r Rule) bool { return hasOwnDestination(r) }

// RuleStats sums one rule's history over a period.
type RuleStats struct {
	Firings int
	// Flaps counts how often the rule was held back for flapping.
	Flaps int
	// Outcomes counts what happened to the notices of firings.
	Outcomes map[string]int
	// MedianFiring is zero when no firing ended.
	MedianFiring time.Duration
	LastFired    time.Time
}

// RuleStatsSince sums the history of every rule since from. Repeated notices of one firing count once.
func (db *DB) RuleStatsSince(ctx context.Context, from time.Time) (map[string]RuleStats, error) {
	out := map[string]RuleStats{}
	if err := db.countOutcomes(ctx, from, out); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		WITH ev AS (
			SELECT rule_id, at, rowid AS n, event <> ? AS up, LAG(event) OVER (PARTITION BY rule_id ORDER BY at, rowid) AS prev
			FROM alert_history WHERE at >= ? AND event IN (?, ?, ?)
		), edges AS (
			-- The resolved row after a flapping notice is not kept, so a firing after one is a new firing.
			SELECT rule_id, at, n, up FROM ev
			WHERE (up = 1 AND COALESCE(prev, ?) <> ?) OR (up = 0 AND prev IS NOT NULL AND prev <> ?)
		), runs AS (
			SELECT rule_id, at, up, CASE WHEN LEAD(up) OVER w = 0 THEN LEAD(at) OVER w END AS ended
			FROM edges WINDOW w AS (PARTITION BY rule_id ORDER BY at, n)
		), firings AS (
			SELECT rule_id, at, (julianday(ended) - julianday(at)) * 86400 AS secs FROM runs WHERE up = 1
		), ranked AS (
			SELECT rule_id, secs, ROW_NUMBER() OVER (PARTITION BY rule_id ORDER BY secs) AS pos,
				COUNT(*) OVER (PARTITION BY rule_id) AS total
			FROM firings WHERE secs IS NOT NULL
		), medians AS (
			SELECT rule_id, AVG(secs) AS median FROM ranked WHERE pos IN ((total + 1) / 2, (total + 2) / 2) GROUP BY rule_id
		)
		SELECT f.rule_id, COUNT(*), MAX(f.at), COALESCE(MAX(m.median), 0)
		FROM firings f LEFT JOIN medians m ON m.rule_id = f.rule_id GROUP BY f.rule_id`,
		EventResolved, fmtTime(from), EventFired, EventFlapping, EventResolved, EventResolved, EventFired, EventResolved)
	if err != nil {
		return nil, fmt.Errorf("alerting: rule stats: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id, last string
			firings  int
			median   float64
		)
		if err := rows.Scan(&id, &firings, &last, &median); err != nil {
			return nil, fmt.Errorf("alerting: scan rule stats: %w", err)
		}
		st := out[id]
		st.Firings, st.MedianFiring = firings, time.Duration(median*float64(time.Second)).Round(time.Second)
		if st.LastFired, err = time.Parse(time.RFC3339Nano, last); err != nil {
			return nil, fmt.Errorf("alerting: parse last firing: %w", err)
		}
		out[id] = st
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate rule stats: %w", err)
	}
	return out, nil
}

func (db *DB) countOutcomes(ctx context.Context, from time.Time, out map[string]RuleStats) error {
	rows, err := db.QueryContext(ctx, `
		SELECT rule_id, event, outcome, COUNT(*) FROM alert_history
		WHERE at >= ? AND event IN (?, ?) GROUP BY rule_id, event, outcome`, fmtTime(from), EventFired, EventFlapping)
	if err != nil {
		return fmt.Errorf("alerting: count outcomes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id, event, outcome string
			n                  int
		)
		if err := rows.Scan(&id, &event, &outcome, &n); err != nil {
			return fmt.Errorf("alerting: scan outcome count: %w", err)
		}
		st := out[id]
		if st.Outcomes == nil {
			st.Outcomes = map[string]int{}
		}
		st.Outcomes[outcome] += n
		if event == EventFlapping {
			st.Flaps += n
		}
		out[id] = st
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("alerting: iterate outcome counts: %w", err)
	}
	return nil
}

// SetRuleLimit changes a threshold rule's limit only while it still has the limit and action the caller saw.
// It returns false when the rule changed or is gone.
func (db *DB) SetRuleLimit(ctx context.Context, id, action string, was, now Limit) (bool, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE alert_rules SET threshold = ?, for_duration_seconds = ?, updated_at = ?
		WHERE id = ? AND kind = ? AND threshold = ? AND for_duration_seconds = ?
		AND COALESCE(action, '') = ?`,
		now.Threshold, int64(now.ForDuration.Seconds()), time.Now().UTC().Format(time.RFC3339Nano),
		id, string(KindThreshold), was.Threshold, int64(was.ForDuration.Seconds()), action)
	if err != nil {
		return false, fmt.Errorf("alerting: set limit of rule %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("alerting: set limit of rule %q: %w", id, err)
	}
	return n > 0, nil
}

// TuningFacts is everything a finding is based on.
type TuningFacts struct {
	Rule  Rule
	Stats RuleStats
	// Muted is set while a silence or window mutes the rule.
	Muted, NoData, TargetGone, NoChannel bool
}

// TuningPolicy holds the live limits for findings.
type TuningPolicy struct {
	Days          int
	NoisyPerWeek  int
	MutedFirings  int
	NoDataMinutes int
}

// NoisyFirings is how many firings in the period count as noisy.
func (p TuningPolicy) NoisyFirings() int {
	return max(1, (p.NoisyPerWeek*p.Days+6)/7)
}

// FiresTooOften reports whether a calmer limit would help this rule.
func (p TuningPolicy) FiresTooOften(s RuleStats) bool {
	return s.Flaps > 0 || s.Firings >= p.NoisyFirings()
}

// OnlySilenced reports whether every notice of this rule's firings was silenced.
func (s RuleStats) OnlySilenced() bool {
	return len(s.Outcomes) == 1 && s.Outcomes[OutcomeSilenced] > 0
}

// FindTuning returns the finding for one rule, empty when it is fine.
func FindTuning(f TuningFacts, p TuningPolicy) TuningFinding {
	switch {
	case !f.Rule.Enabled:
		return ""
	case f.TargetGone:
		return FindingTargetGone
	case f.Muted && f.Stats.OnlySilenced() && f.Stats.Firings >= p.MutedFirings:
		return FindingAlwaysMuted
	case f.NoData:
		return FindingNoData
	case f.NoChannel:
		return FindingNoChannel
	case f.Stats.Flaps > 0:
		return FindingFlapping
	case f.Stats.Firings >= p.NoisyFirings():
		return FindingNoisy
	default:
		return ""
	}
}

// TuningReason says in one sentence what is wrong.
func TuningReason(finding TuningFinding, f TuningFacts, p TuningPolicy) string {
	switch finding {
	case FindingTargetGone:
		return fmt.Sprintf("It watches %s, which no longer exists, so it can never fire.", strings.TrimPrefix(f.Rule.ResourceID, "service:"))
	case FindingAlwaysMuted:
		return fmt.Sprintf("It fired %d times in %d days and was muted every time, so nobody was told.", f.Stats.Firings, p.Days)
	case FindingNoData:
		return fmt.Sprintf("No %s reading arrived in the last %d minutes, so it cannot fire.", f.Rule.Metric, p.NoDataMinutes)
	case FindingNoChannel:
		return "It has no notification channel and no route sends it anywhere, so it only shows in the inbox."
	case FindingFlapping:
		return fmt.Sprintf("It kept switching between firing and resolved: %d firings in %d days.", f.Stats.Firings, p.Days)
	case FindingNoisy:
		return fmt.Sprintf("It fired %d times in %d days.", f.Stats.Firings, p.Days)
	default:
		return ""
	}
}
