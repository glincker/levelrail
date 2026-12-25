package jobhealth

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var testPolicy = Policy{MinRuns: 4, HeadroomPercent: 25, NearPercent: 80, MemoryStepPercent: 50,
	MemoryServerPercent: 50, SlowerPercent: 50, KillForgetSuccesses: 3, MinOverlaps: 2, SlowerMin: 30 * time.Second}

func history(spec ...Run) []Run {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range spec {
		if spec[i].Trigger == "" {
			spec[i].Trigger = store.ScheduledTaskTriggerSchedule
		}
		spec[i].Started = at.Add(time.Duration(i) * time.Hour)
		end := spec[i].Started.Add(spec[i].Duration)
		spec[i].Finished = &end
	}
	return spec
}

func ok(d time.Duration) Run {
	return Run{Status: store.ScheduledTaskStatusSuccess, Duration: d, Attempts: 1}
}

func cut(d time.Duration) Run {
	return Run{Status: store.ScheduledTaskStatusTimeout, Duration: d, Attempts: 1}
}

func killed() Run {
	return Run{Status: store.ScheduledTaskStatusFailed, Message: oomMessage, Duration: time.Second}
}

func killedAt(mb int) Run {
	r := killed()
	r.Message = KillMessage(r.Message, mb)
	return r
}

func manual() Run {
	r := ok(time.Minute)
	r.Trigger = store.ScheduledTaskTriggerManual
	return r
}

func TestAnalyze(t *testing.T) {
	base := Job{Mode: store.ScheduledTaskModeFresh, Concurrency: store.ScheduledTaskConcurrencyForbid,
		Timeout: 10 * time.Minute, TimeoutSeconds: 600, MaxTimeout: time.Hour, WarnAfterSeconds: 1, ServerBytes: 8 << 30}
	with := func(f func(*Job)) Job { j := base; f(&j); return j }
	nine := 9 * time.Minute
	cases := []struct {
		name          string
		job           Job
		runs          []Run
		finding, note string
		to            string
	}{
		{"timeout too short, the cut run is not in the percentiles", base,
			history(ok(nine), ok(nine), ok(nine), cut(10*time.Minute)), TimeoutTooShort, "", "780"},
		{"hanging job gets no larger number", base,
			history(ok(time.Second), ok(time.Second), ok(time.Second), cut(10*time.Minute)), NeverFinishes, NoteCheckOutput, ""},
		{"timeout under an older lower limit is ignored", base,
			history(ok(nine), ok(nine), ok(nine), cut(5*time.Minute)), "", "", ""},
		{"few runs suggest nothing", base, history(ok(nine), cut(10*time.Minute)), TimeoutTooShort, NoteTooFewRuns, ""},
		{"memory kill steps the limit", with(func(j *Job) { j.MemoryLimitMB = 512 }),
			history(ok(1), ok(1), ok(1), killed()), OutOfMemory, "", "768"},
		{"memory never passes the server share", with(func(j *Job) { j.MemoryLimitMB = 4096 }),
			history(ok(1), ok(1), ok(1), killed()), OutOfMemory, NoteAtServerLimit, ""},
		{"app memory is not changed here", base, history(ok(1), ok(1), ok(1), killed()), OutOfMemory, NoteAppLimit, ""},
		{"old kills are forgotten", with(func(j *Job) { j.MemoryLimitMB = 512 }),
			history(killed(), ok(1), ok(1), ok(1)), "", "", ""},
		{"a failure that only mentions memory is no kill", base,
			history(ok(1), ok(1), ok(1), Run{Status: store.ScheduledTaskStatusFailed, Message: "out of memory"}), "", "", ""},
		{"overlap suggests skip", with(func(j *Job) { j.Concurrency = store.ScheduledTaskConcurrencyAllow }),
			history(ok(150*time.Minute), ok(time.Minute), ok(time.Minute), ok(time.Minute)), OverlapsItself, "", store.ScheduledTaskConcurrencyForbid},
		{"one overlap is not enough", with(func(j *Job) { j.Concurrency = store.ScheduledTaskConcurrencyAllow }),
			history(ok(90*time.Minute), ok(time.Minute), ok(time.Minute), ok(time.Minute)), "", "", ""},
		{"manual runs are no overlap", with(func(j *Job) { j.Concurrency = store.ScheduledTaskConcurrencyAllow }),
			history(ok(150*time.Minute), manual(), manual(), ok(time.Minute)), "", "", ""},
		{"kills below the raised limit do not count", with(func(j *Job) { j.MemoryLimitMB = 768 }),
			history(ok(1), ok(1), ok(1), killedAt(512)), "", "", ""},
		{"a kill at the current limit counts after a success", with(func(j *Job) { j.MemoryLimitMB = 512 }),
			history(ok(1), ok(1), killedAt(512), ok(1)), OutOfMemory, "", "768"},
		{"retried timeout without a recorded limit claims nothing", base,
			history(ok(nine), ok(nine), ok(nine), Run{Status: store.ScheduledTaskStatusTimeout, Duration: time.Hour, Attempts: 3}), "", "", ""},
		{"retried timeout does not inflate the suggestion", base,
			history(ok(nine), ok(nine), ok(nine), Run{Status: store.ScheduledTaskStatusTimeout, Duration: time.Hour, Attempts: 3, Message: "command timed out after 10m0s"}), TimeoutTooShort, "", "780"},
		{"longer than its interval", with(func(j *Job) { j.Interval = time.Minute }),
			history(ok(nine), ok(nine), ok(nine), ok(nine)), LongerThanInterval, NoteChooseInterval, ""},
		{"sudden slowdown", base, history(ok(time.Minute), ok(time.Minute), ok(5*time.Minute), ok(5*time.Minute)), SlowerThanBefore, "", ""},
		{"warning from the longest run", with(func(j *Job) { j.WarnAfterSeconds = 0 }),
			history(ok(time.Minute), ok(time.Minute), ok(time.Minute), ok(time.Minute)), NoWarningSet, "", "120"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Analyze(c.job, c.runs, testPolicy)
			to := ""
			if got.Change != nil {
				to = got.Change.To
			}
			if got.Finding != c.finding || got.Note != c.note || to != c.to {
				t.Fatalf("finding %q note %q to %q, want %q %q %q", got.Finding, got.Note, to, c.finding, c.note, c.to)
			}
		})
	}
}
