package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/jobhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	// jobHealthRuns is the most history one job is judged on, the run list's own ceiling.
	jobHealthRuns = 500
	// jobHealthOccurrences is how many upcoming starts the shortest interval is taken from.
	jobHealthOccurrences = 8
)

type jobHealthChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// jobHealthRow never carries the command or any output.
type jobHealthRow struct {
	App     string `json:"app"`
	JobID   string `json:"job_id"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Enabled bool   `json:"enabled"`
	// Declared jobs come from app.yaml and can only be changed there.
	Declared                bool             `json:"declared,omitempty"`
	Runs                    int              `json:"runs"`
	From                    *time.Time       `json:"from,omitempty"`
	To                      *time.Time       `json:"to,omitempty"`
	MedianMS                int64            `json:"median_ms"`
	P95MS                   int64            `json:"p95_ms"`
	LongestMS               int64            `json:"longest_ms"`
	SlowerPercent           int              `json:"slower_percent,omitempty"`
	Overlaps                int              `json:"overlaps"`
	Skipped                 int              `json:"skipped"`
	Timeouts                int              `json:"timeouts"`
	MemoryKills             int              `json:"memory_kills"`
	EffectiveTimeoutSeconds int              `json:"effective_timeout_seconds"`
	TooFew                  bool             `json:"too_few,omitempty"`
	Finding                 string           `json:"finding,omitempty"`
	Note                    string           `json:"note,omitempty"`
	Change                  *jobHealthChange `json:"change,omitempty"`
	// PlanHash binds the change to the configuration it was made from.
	PlanHash string `json:"plan_hash,omitempty"`
	// Error marks a job whose history could not be read; its other figures are empty.
	Error string `json:"error,omitempty"`
}

type jobHealthResource struct {
	MinRuns int            `json:"min_runs"`
	Jobs    []jobHealthRow `json:"jobs"`
	// Truncated means more jobs exist than one list judges; ask per app to see them.
	Truncated bool `json:"truncated,omitempty"`
}

func (rt *Router) registerJobHealthRoutes(mux *http.ServeMux) {
	// ref: a41158e0e04f
	// Scheduled jobs that fail or run close to their limits, each with a suggested change.
	mux.HandleFunc("GET /api/v1/jobs/health", rt.requireAbility(AbilityRead, rt.handleJobHealth))
	// Applies the suggested changes picked from the job health report.
	mux.HandleFunc("POST /api/v1/jobs/health/apply", rt.requireAbility(AbilityWrite, rt.handleApplyJobHealth))
}

func (rt *Router) jobHealthPolicy(ctx context.Context) jobhealth.Policy {
	n := func(key string) int { return rt.runtimeSettings.Int(ctx, key) }
	return jobhealth.Policy{
		MinRuns:             n(runtimesettings.KeyJobHealthMinRuns),
		HeadroomPercent:     n(runtimesettings.KeyJobHealthHeadroomPercent),
		NearPercent:         n(runtimesettings.KeyJobHealthNearLimitPercent),
		MemoryStepPercent:   n(runtimesettings.KeyJobHealthMemoryStepPercent),
		MemoryServerPercent: n(runtimesettings.KeyJobHealthMemoryServerPercent),
		SlowerPercent:       n(runtimesettings.KeyJobHealthSlowerPercent),
		SlowerMin:           time.Duration(n(runtimesettings.KeyJobHealthSlowerMinSeconds)) * time.Second,
		KillForgetSuccesses: n(runtimesettings.KeyJobHealthKillForgetRuns),
		MinOverlaps:         n(runtimesettings.KeyJobHealthMinOverlaps),
	}
}

func (rt *Router) jobTimeout(t store.ScheduledTask, background bool) time.Duration {
	if r, ok := rt.scheduledTaskRunner.(interface {
		EffectiveTimeout(store.ScheduledTask, bool) time.Duration
	}); ok {
		return r.EffectiveTimeout(t, background)
	}
	if t.TimeoutSeconds > 0 {
		return time.Duration(t.TimeoutSeconds) * time.Second
	}
	return scheduledtask.DefaultLimits().DefaultTimeout
}

// jobInterval is the shortest gap between upcoming starts, 0 for a chained or unreadable schedule.
func jobInterval(t store.ScheduledTask, now time.Time) time.Duration {
	sched, err := cronexpr.Parse(t.Schedule)
	if err != nil {
		return 0
	}
	loc, err := time.LoadLocation(orUTC(t.Timezone))
	if err != nil {
		return 0
	}
	var shortest time.Duration
	prev := cronexpr.NextInLocation(sched, now, loc)
	for range jobHealthOccurrences {
		next := cronexpr.NextInLocation(sched, prev, loc)
		if prev.IsZero() || !next.After(prev) {
			break
		}
		if gap := next.Sub(prev); shortest == 0 || gap < shortest {
			shortest = gap
		}
		prev = next
	}
	return shortest
}

func (rt *Router) jobServerBytes(ctx context.Context, app string, now time.Time) int64 {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return 0
	}
	// A cluster app's jobs do not use this server's memory.
	if _, cluster := rt.appK8sTargetOf(ctx, app); cluster {
		return 0
	}
	node := rt.advisorNodeOf(svc.NodeID)
	return rt.serverMemoryBytes(ctx, node, node == rt.advisorNodeOf(""), now.Add(-time.Hour), now)
}

// jobReport judges one job by its recorded runs.
func (rt *Router) jobReport(ctx context.Context, t store.ScheduledTask) (jobhealth.Report, time.Duration, error) {
	runs, err := rt.scheduledTasks.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{ServiceName: t.ServiceName, TaskID: t.ID, Limit: jobHealthRuns})
	if err != nil {
		return jobhealth.Report{}, 0, fmt.Errorf("list job runs: %w", err)
	}
	in := make([]jobhealth.Run, len(runs))
	for i, r := range runs {
		in[i] = jobhealth.Run{Status: r.Status, Message: r.Message, Trigger: r.Trigger, Started: r.StartedAt, Finished: r.FinishedAt,
			Duration: time.Duration(r.DurationMS) * time.Millisecond, Attempts: r.Attempts}
	}
	now := time.Now()
	probe := t
	probe.TimeoutSeconds = int(^uint32(0) >> 1)
	res := rt.jobResource(ctx, t)
	background := res.HTTP != nil && res.HTTP.Background
	job := jobhealth.Job{
		Mode: t.Mode, Concurrency: t.ConcurrencyPolicy, Timeout: rt.jobTimeout(t, background), TimeoutSeconds: t.TimeoutSeconds,
		MaxTimeout: rt.jobTimeout(probe, background), MemoryLimitMB: t.MemoryLimitMB, WarnAfterSeconds: t.WarnAfterSeconds,
	}
	if t.Enabled && res.AfterJob == "" {
		job.Interval = jobInterval(t, now)
	}
	if t.MemoryLimitMB > 0 {
		job.ServerBytes = rt.jobServerBytes(ctx, t.ServiceName, now)
	}
	return jobhealth.Analyze(job, in, rt.jobHealthPolicy(ctx)), job.Timeout, nil
}

func (rt *Router) jobHealthRowFor(ctx context.Context, t store.ScheduledTask) (jobHealthRow, error) {
	rep, limit, err := rt.jobReport(ctx, t)
	if err != nil {
		return jobHealthRow{}, err
	}
	row := jobHealthRow{
		App: t.ServiceName, JobID: t.ID, Name: cmp.Or(t.Name, t.ID), Mode: t.Mode, Enabled: t.Enabled,
		Declared: t.Source == store.ScheduledTaskSourceSpec,
		Runs:     rep.Runs, MedianMS: rep.Median.Milliseconds(), P95MS: rep.P95.Milliseconds(), LongestMS: rep.Longest.Milliseconds(),
		SlowerPercent: rep.SlowerPercent, Overlaps: rep.Overlaps, Skipped: rep.Skipped, Timeouts: rep.Timeouts,
		MemoryKills: rep.MemoryKills, EffectiveTimeoutSeconds: int(limit / time.Second),
		TooFew: rep.TooFew, Finding: rep.Finding, Note: rep.Note,
	}
	if rep.Runs > 0 {
		row.From, row.To = &rep.From, &rep.To
	}
	if c := rep.Change; c != nil {
		row.Change = &jobHealthChange{Field: c.Field, From: c.From, To: c.To}
		if !row.Declared {
			row.PlanHash = rt.jobPlanHash(t, *row.Change)
		}
	}
	return row, nil
}

// handleJobHealth serves GET /api/v1/jobs/health, limited to apps the caller can read.
func (rt *Router) handleJobHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := jobHealthResource{MinRuns: rt.runtimeSettings.Int(ctx, runtimesettings.KeyJobHealthMinRuns), Jobs: []jobHealthRow{}}
	if rt.scheduledTasks == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	canSee, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: job health: resolve caller", err)
		return
	}
	apps, err := listAppHeads(ctx, rt.apps, store.AppListFilter{})
	if err != nil {
		rt.internalError(w, "api: job health: list apps", err)
		return
	}
	only := r.URL.Query().Get("app")
	var names []string
	for _, svc := range apps {
		if (only == "" || svc.Name == only) && !store.IsCanaryService(svc.Name) && canSee(svc.Name) {
			names = append(names, svc.Name)
		}
	}
	byApp, err := rt.tasksForServices(ctx, names)
	if err != nil {
		rt.internalError(w, "api: job health: list jobs", err)
		return
	}
	slices.Sort(names)
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyJobHealthListMax)
	for _, name := range names {
		for _, t := range byApp[name] {
			if isOneShotTask(t) {
				continue
			}
			if len(out.Jobs) >= limit {
				out.Truncated = true
				writeJSON(w, http.StatusOK, out)
				return
			}
			row, err := rt.jobHealthRowFor(ctx, t)
			if err != nil {
				rt.logger.Warn("api: job health: judge job failed", slog.String("error", err.Error()), slog.String("id", t.ID))
				row = jobHealthRow{App: t.ServiceName, JobID: t.ID, Name: cmp.Or(t.Name, t.ID), Mode: t.Mode, Enabled: t.Enabled,
					Error: "the run history could not be read"}
			}
			out.Jobs = append(out.Jobs, row)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type jobReasonKey struct {
	rt *Router
	id string
}

// jobReasonCause changes with every new run and every limit edit, so a cached reason never outlives its cause.
type jobReasonCause struct {
	lastRun         int64
	failures        int
	timeout, memory int
}

type jobReason struct {
	cause         jobReasonCause
	at            time.Time
	finding, text string
}

// ponytail: one entry per job; those of deleted jobs stay until restart.
var jobReasons sync.Map

// addJobHealthReason says on a failing job's attention item which limit its runs do not fit.
func (rt *Router) addJobHealthReason(ctx context.Context, t store.ScheduledTask, detail *string, params map[string]string) {
	key := jobReasonKey{rt: rt, id: t.ID}
	cause := jobReasonCause{failures: t.ConsecutiveFailures, timeout: t.TimeoutSeconds, memory: t.MemoryLimitMB}
	if t.LastRunAt != nil {
		cause.lastRun = t.LastRunAt.UnixNano()
	}
	keep := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyJobHealthAttentionCache)) * time.Second
	reason, ok := jobReason{}, false
	if v, found := jobReasons.Load(key); found {
		reason, ok = v.(jobReason)
		ok = ok && reason.cause == cause && time.Since(reason.at) < keep
	}
	if !ok {
		rep, _, err := rt.jobReport(ctx, t)
		if err != nil {
			rt.logger.Warn("api: attention feed: job health failed", slog.String("error", err.Error()), slog.String("id", t.ID))
			return
		}
		reason = jobReason{cause: cause, at: time.Now()}
		switch {
		case rep.Change == nil:
		case rep.Finding == jobhealth.OutOfMemory:
			reason.finding, reason.text = rep.Finding, "; killed for memory "+strconv.Itoa(rep.MemoryKills)+" times, a higher limit is suggested on the jobs page"
		case rep.Finding == jobhealth.TimeoutTooShort:
			reason.finding, reason.text = rep.Finding, "; stopped by its timeout "+strconv.Itoa(rep.Timeouts)+" times, a longer one is suggested on the jobs page"
		}
		jobReasons.Store(key, reason)
	}
	if reason.finding != "" {
		params["finding"] = reason.finding
		*detail += reason.text
	}
}
