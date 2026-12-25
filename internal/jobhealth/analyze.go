// Package jobhealth reads a scheduled job's recorded runs and says which limit does not fit them.
package jobhealth

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Findings, one per job at most.
const (
	OutOfMemory        = "out_of_memory"
	NeverFinishes      = "never_finishes"
	TimeoutTooShort    = "timeout_too_short"
	LongerThanInterval = "longer_than_interval"
	OverlapsItself     = "overlaps_itself"
	SlowerThanBefore   = "slower_than_before"
	NoWarningSet       = "no_warning_set"
)

// Notes say why a finding has no change, or what the change does not solve.
const (
	NoteTooFewRuns     = "too_few_runs"
	NoteCheckOutput    = "check_output"
	NoteAtCeiling      = "at_timeout_ceiling"
	NoteAppLimit       = "app_limit"
	NoteServerUnknown  = "server_memory_unknown"
	NoteAtServerLimit  = "at_server_limit"
	NoteChooseInterval = "choose_interval"
)

// Job fields a change may set.
const (
	FieldTimeout     = "timeout_seconds"
	FieldConcurrency = "concurrency_policy"
	FieldMemory      = "memory_limit_mb"
	FieldWarnAfter   = "warn_after_seconds"
)

const mib = 1 << 20

// Run is one recorded run.
type Run struct {
	Status, Message, Trigger string
	Started                  time.Time
	Finished                 *time.Time
	Duration                 time.Duration
	Attempts                 int
}

// Job is the configuration the runs are judged against.
type Job struct {
	Mode, Concurrency string
	// Timeout is the limit in force; TimeoutSeconds is what is stored, 0 meaning the default.
	Timeout          time.Duration
	TimeoutSeconds   int
	MaxTimeout       time.Duration
	MemoryLimitMB    int
	WarnAfterSeconds int
	// Interval is the shortest gap between two scheduled starts, 0 when the job has no schedule.
	Interval    time.Duration
	ServerBytes int64
}

// Policy holds the thresholds, all runtime settings.
type Policy struct {
	MinRuns, HeadroomPercent, NearPercent           int
	MemoryStepPercent, MemoryServerPercent          int
	SlowerPercent, KillForgetSuccesses, MinOverlaps int
	SlowerMin                                       time.Duration
}

// Change sets one field of the job; From is the stored value it replaces.
type Change struct {
	Field string
	From  string
	To    string
}

// Report is what the runs say about one job.
type Report struct {
	Runs, Successes      int
	From, To             time.Time
	Median, P95, Longest time.Duration
	// SlowerPercent is how much the newer half's median grew over the older half's.
	SlowerPercent                            int
	Overlaps, Skipped, Timeouts, MemoryKills int
	TooFew                                   bool
	Finding, Note                            string
	Change                                   *Change
}

// Analyze judges job by runs, given in any order.
func Analyze(job Job, runs []Run, p Policy) Report {
	// ref: 93d86f4dd97d
	sorted := slices.Clone(runs)
	slices.SortStableFunc(sorted, func(a, b Run) int { return a.Started.Compare(b.Started) })
	var rep Report
	var ok []time.Duration
	var lastEnd time.Time
	var longestCut time.Duration
	executed, retried := 0, 0
	for _, r := range sorted {
		rep.Runs++
		if rep.From.IsZero() {
			rep.From = r.Started
		}
		rep.To = r.Started
		switch r.Status {
		case store.ScheduledTaskStatusSkippedConcurrency:
			rep.Skipped++
			continue
		case store.ScheduledTaskStatusSuccess:
			executed++
			// A retried run's duration covers several attempts, so it says nothing about one.
			if r.Attempts <= 1 {
				ok = append(ok, r.Duration)
			} else {
				retried++
			}
		case store.ScheduledTaskStatusFailed:
			executed++
		case store.ScheduledTaskStatusTimeout:
			executed++
			// Only a run cut at this limit counts, so a raised limit clears older timeouts.
			if cut, took := cutAt(r, job.Timeout); cut {
				rep.Timeouts++
				longestCut = max(longestCut, took)
			}
		case store.ScheduledTaskStatusReplaced:
		default:
			continue
		}
		// A manual run next to a scheduled one says nothing about the schedule.
		if r.Finished != nil && r.Trigger == store.ScheduledTaskTriggerSchedule {
			if r.Started.Before(lastEnd) {
				rep.Overlaps++
			}
			if r.Finished.After(lastEnd) {
				lastEnd = *r.Finished
			}
		}
	}
	rep.MemoryKills = recentKills(sorted, job.MemoryLimitMB, p.KillForgetSuccesses)
	rep.Successes = len(ok)
	rep.SlowerPercent = slowdown(ok, p)
	byLength := slices.Clone(ok)
	slices.Sort(byLength)
	rep.Median, rep.P95 = percentile(byLength, 50), percentile(byLength, 95)
	if len(byLength) > 0 {
		rep.Longest = byLength[len(byLength)-1]
	}
	rep.TooFew = executed < p.MinRuns
	judge(job, &rep, byLength, longestCut, retried, p)
	if rep.Change != nil && rep.TooFew {
		rep.Change = nil
		rep.Note = NoteTooFewRuns
	}
	return rep
}

func judge(job Job, rep *Report, ok []time.Duration, longestCut time.Duration, retried int, p Policy) {
	allow := job.Concurrency == "" || job.Concurrency == store.ScheduledTaskConcurrencyAllow
	switch {
	case rep.MemoryKills > 0:
		rep.Finding = OutOfMemory
		rep.Change, rep.Note = memoryChange(job, p)
	case rep.Timeouts > 0 && finishedNear(ok, job.Timeout, p.NearPercent):
		rep.Finding = TimeoutTooShort
		base := max(job.Timeout, rep.Longest)
		if job.TimeoutSeconds == 0 {
			base = max(base, longestCut)
		}
		to := roundUp(grow(base, p.HeadroomPercent))
		if job.MaxTimeout > 0 {
			to = min(to, job.MaxTimeout)
		}
		if to <= job.Timeout {
			rep.Note = NoteAtCeiling
			return
		}
		rep.Change = secondsChange(FieldTimeout, job.TimeoutSeconds, to)
	// Successes that needed retries have no usable duration, so neither claim is made then.
	case rep.Timeouts > 0 && (len(ok) > 0 || retried == 0):
		rep.Finding, rep.Note = NeverFinishes, NoteCheckOutput
	case job.Interval > 0 && rep.Median > job.Interval:
		rep.Finding, rep.Note = LongerThanInterval, NoteChooseInterval
		if allow {
			rep.Change = skipOverlap(job)
		}
	case allow && rep.Overlaps > 0 && rep.Overlaps >= p.MinOverlaps:
		rep.Finding = OverlapsItself
		rep.Change = skipOverlap(job)
	case rep.SlowerPercent >= p.SlowerPercent:
		rep.Finding = SlowerThanBefore
	case job.WarnAfterSeconds == 0 && len(ok) >= p.MinRuns:
		to := max(roundUp(grow(rep.Longest, p.HeadroomPercent)), p.SlowerMin)
		if to > 0 && to < job.Timeout {
			rep.Finding = NoWarningSet
			rep.Change = secondsChange(FieldWarnAfter, 0, to)
		}
	}
}

// skipOverlap never proposes replace, which would stop a run that is writing.
func skipOverlap(job Job) *Change {
	return &Change{Field: FieldConcurrency, From: job.Concurrency, To: store.ScheduledTaskConcurrencyForbid}
}

func secondsChange(field string, from int, to time.Duration) *Change {
	return &Change{Field: field, From: strconv.Itoa(from), To: strconv.Itoa(int(to / time.Second))}
}

// memoryChange proposes a step, since no peak is stored; a killed run only proves the peak passed the limit.
func memoryChange(job Job, p Policy) (*Change, string) {
	if job.Mode != store.ScheduledTaskModeFresh || job.MemoryLimitMB <= 0 {
		return nil, NoteAppLimit
	}
	if job.ServerBytes <= 0 {
		return nil, NoteServerUnknown
	}
	ceiling := int(job.ServerBytes / mib * int64(p.MemoryServerPercent) / 100)
	to := min(job.MemoryLimitMB+(job.MemoryLimitMB*p.MemoryStepPercent+99)/100, ceiling)
	if to <= job.MemoryLimitMB {
		return nil, NoteAtServerLimit
	}
	return &Change{Field: FieldMemory, From: strconv.Itoa(job.MemoryLimitMB), To: strconv.Itoa(to)}, ""
}

// recentKills counts reported memory kills at the current limit or above, until enough successes followed.
// A kill with no recorded limit counts only while nothing succeeded after it.
func recentKills(oldestFirst []Run, limitMB, forget int) int {
	kills, successes := 0, 0
	for i := len(oldestFirst) - 1; i >= 0 && successes < forget; i-- {
		r := oldestFirst[i]
		if r.Status == store.ScheduledTaskStatusSuccess {
			successes++
			continue
		}
		killed, at := killLimit(r.Message)
		if r.Status != store.ScheduledTaskStatusFailed || !killed {
			continue
		}
		if (at == 0 && successes == 0) || (at > 0 && limitMB > 0 && at >= limitMB) {
			kills++
		}
	}
	return kills
}

// cutAt says whether a timed out run was cut at limit, and how long that attempt took.
// A retried run's duration covers every attempt, so only its recorded message can tell, with no duration.
func cutAt(r Run, limit time.Duration) (bool, time.Duration) {
	if r.Attempts <= 1 {
		return r.Duration+time.Second >= limit, r.Duration
	}
	_, after, found := strings.Cut(r.Message, "timed out after ")
	if !found {
		return false, 0
	}
	recorded, err := time.ParseDuration(strings.TrimSpace(after))
	return err == nil && recorded >= limit, 0
}

func finishedNear(ok []time.Duration, limit time.Duration, nearPercent int) bool {
	return len(ok) > 0 && ok[len(ok)-1] >= limit*time.Duration(nearPercent)/100
}

func slowdown(oldestFirst []time.Duration, p Policy) int {
	if len(oldestFirst) < p.MinRuns || len(oldestFirst) < 2 {
		return 0
	}
	half := len(oldestFirst) / 2
	older, newer := slices.Clone(oldestFirst[:half]), slices.Clone(oldestFirst[half:])
	slices.Sort(older)
	slices.Sort(newer)
	was, now := percentile(older, 50), percentile(newer, 50)
	if was <= 0 || now-was < p.SlowerMin {
		return 0
	}
	return int((now - was) * 100 / was)
}

// percentile is the nearest rank of an ascending list.
func percentile(sorted []time.Duration, pct int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[max((len(sorted)*pct+99)/100, 1)-1]
}

func grow(d time.Duration, percent int) time.Duration {
	return d + d*time.Duration(percent)/100
}

// roundUp goes to whole minutes from one minute on, otherwise whole seconds.
func roundUp(d time.Duration) time.Duration {
	unit := time.Second
	if d >= time.Minute {
		unit = time.Minute
	}
	return (d + unit - 1) / unit * unit
}
