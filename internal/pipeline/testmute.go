package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type testMuteStore interface {
	ListActivePipelineTestMutes(ctx context.Context, pipelineID string, now time.Time) ([]store.PipelineTestMute, error)
	ScanPipelineTestHistory(ctx context.Context, pipelineID string, f store.PipelineTestFilter, fn func(store.PipelineTest, []store.PipelineTestObservation)) (truncated bool, err error)
	ListPipelineTestReports(ctx context.Context, runID string) (map[string]store.PipelineTestReport, error)
}

// testFailureExit is the only exit code that counts as "tests failed"; anything else is a crash.
const testFailureExit = 1

// muteState is what a muted pass needs to know about the step that failed, in this process only.
type muteState struct {
	// since is the job container's clock when the last main step started, 0 when unknown.
	since    int64
	step     int
	exit     int
	failed   bool
	names    []string
	eligible bool
}

type testID struct{ suite, class, name string }

// lastMainStep is the only step a mute can excuse: nothing after it was skipped by its failure.
func (jr *jobRun) lastMainStep() int {
	// ref: 105aa5afd85c
	last := -1
	for k, p := range jr.plan {
		if !p.Finally {
			last = k
		}
	}
	return last
}

func (jr *jobRun) activeTestMutes(ctx context.Context) []store.PipelineTestMute {
	st, ok := jr.e.cfg.Store.(testMuteStore)
	// Untrusted code writes its own reports and could name its failures after a muted test.
	if !ok || jr.run.Isolation != "" || len(jr.jd.Reports) == 0 {
		return nil
	}
	mutes, err := st.ListActivePipelineTestMutes(ctx, jr.run.PipelineID, jr.e.cfg.Now())
	if err != nil {
		jr.e.cfg.Logger.Warn("pipeline: read test mutes failed", slog.String("run_id", jr.run.ID), slog.String("error", err.Error()))
		return nil
	}
	key := testHistoryKey(jr.jd, jr.row.Key, jr.row.MatrixJSON)
	out := mutes[:0]
	for _, m := range mutes {
		if m.JobKey == key {
			out = append(out, m)
		}
	}
	return out
}

// simpleCommand reports whether a script is one plain command, so its exit code can only be that
// command's. Quoted operators are refused too: telling them apart would need a shell parser.
func simpleCommand(script string) bool {
	script = strings.TrimSpace(script)
	// Every shell compound needs one of these characters, except a negated command.
	if script == "" || strings.ContainsAny(script, "\n\r;&|`(") {
		return false
	}
	return strings.Fields(script)[0] != "!"
}

// markStepStart stamps the last main step, so that reports older than it are never trusted.
func (jr *jobRun) markStepStart(ctx context.Context, k int, kind string) {
	last := jr.lastMainStep()
	// Finally steps run later and must not erase what the main steps recorded.
	if k > last {
		return
	}
	jr.mute = muteState{}
	if k != last || len(jr.activeTestMutes(ctx)) == 0 {
		return
	}
	if kind != KindTest || !simpleCommand(jr.stepAt(jr.plan[k]).With["command"]) {
		jr.logJob("muted tests are not applied: the job's last step must be a test step that runs one simple command")
		return
	}
	jr.mu.Lock()
	cid := jr.containerID
	jr.mu.Unlock()
	since, err := containerClock(ctx, jr.rt, cid)
	if err != nil {
		jr.logJob("muted tests are not applied: the job container's clock could not be read")
		return
	}
	jr.mute.since, jr.mute.step = since, k
}

func containerClock(ctx context.Context, rt Runtime, cid string) (int64, error) {
	rc, err := rt.ExecWithInput(ctx, cid, []string{"sh", "-s"}, strings.NewReader("date +%s\n"))
	if err != nil {
		return 0, fmt.Errorf("exec: %w", err)
	}
	defer func() { _ = rc.Close() }()
	var out string
	if err := readLines(rc, func(line string) { out = line }); err != nil {
		return 0, fmt.Errorf("read clock: %w", err)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New("unreadable clock")
	}
	return n, nil
}

// noteStepFailure records a final step failure that a mute may excuse.
func (jr *jobRun) noteStepFailure(k int, exit *int) {
	jr.mu.Lock()
	earlier := jr.failed
	jr.mu.Unlock()
	// An earlier failure stays a failure whatever the last step's tests say.
	if earlier || jr.mute.since == 0 || jr.mute.step != k || exit == nil {
		return
	}
	jr.mute.exit, jr.mute.failed = *exit, true
}

// muteRefusal says why a failed job stays failed, or returns the muted tests that excuse it.
func muteRefusal(exit int, b *reportBuilder, jobKey string, mutes []store.PipelineTestMute) (muted []string, why string) {
	muting := map[testID]bool{}
	for _, m := range mutes {
		if m.JobKey == jobKey {
			muting[testID{m.Suite, m.Class, m.Name}] = true
		}
	}
	switch {
	case exit != testFailureExit:
		return nil, fmt.Sprintf("the step exited with code %d, only code %d is read as test failures", exit, testFailureExit)
	case b.unreliable || b.withhold || b.rep.Truncated:
		return nil, "the test reports are missing, older than the step, incomplete or unreadable"
	case len(b.failing) == 0:
		return nil, "the reports name no failed test"
	}
	seen := map[testID]bool{}
	for _, id := range b.failing {
		if !muting[id] {
			return nil, "a test that is not muted failed: " + strings.TrimSpace(id.class+" "+id.name)
		}
		if !seen[id] {
			seen[id] = true
			muted = append(muted, strings.TrimSpace(id.class+" "+id.name))
		}
	}
	return muted, ""
}

// lastCompleteRun finds the newest run on ref ("" for any) whose job succeeded with whole reports.
func (jr *jobRun) lastCompleteRun(ctx context.Context, st testMuteStore, ref string) (tests map[testID]bool, total int, err error) {
	runs := map[int]map[testID]bool{}
	ids := map[int]string{}
	filter := store.PipelineTestFilter{Ref: ref, JobKey: testHistoryKey(jr.jd, jr.row.Key, jr.row.MatrixJSON)}
	if _, err := st.ScanPipelineTestHistory(ctx, jr.run.PipelineID, filter, func(t store.PipelineTest, obs []store.PipelineTestObservation) {
		for _, o := range obs {
			if runs[o.RunNumber] == nil {
				runs[o.RunNumber], ids[o.RunNumber] = map[testID]bool{}, o.RunID
			}
			runs[o.RunNumber][testID{t.Suite, t.Class, t.Name}] = true
		}
	}); err != nil {
		return nil, 0, err
	}
	for _, n := range slices.Backward(slices.Sorted(maps.Keys(runs))) {
		jobs, err := jr.e.cfg.Store.ListPipelineJobs(ctx, ids[n])
		if err != nil {
			return nil, 0, err
		}
		if !slices.ContainsFunc(jobs, func(j store.PipelineJob) bool {
			return j.Key == jr.row.Key && j.Status == store.PipelineStatusSucceeded
		}) {
			continue
		}
		reports, err := st.ListPipelineTestReports(ctx, ids[n])
		if err != nil {
			return nil, 0, err
		}
		if rep, ok := reports[jr.row.Key]; ok && !rep.Truncated && len(rep.Warnings) == 0 {
			return runs[n], rep.Total, nil
		}
	}
	return nil, 0, nil
}

// incompleteReport says why the report may not cover every test of the job, or returns "". A runner
// that stopped early can exit with 1 and name only the muted failure.
func (jr *jobRun) incompleteReport(ctx context.Context, b *reportBuilder) string {
	st, ok := jr.e.cfg.Store.(testMuteStore)
	if !ok || !b.history {
		return "the test history is off, so the report cannot be compared with an earlier run"
	}
	if jr.jd.Parallel > 1 {
		return "a parallel job's report covers only its own shard"
	}
	var tests map[testID]bool
	var total int
	// Another branch may have different tests, so it is only the fallback.
	for _, ref := range []string{jr.run.Ref, ""} {
		var err error
		if tests, total, err = jr.lastCompleteRun(ctx, st, ref); err != nil {
			jr.e.cfg.Logger.Warn("pipeline: read test history failed", slog.String("run_id", jr.run.ID), slog.String("error", err.Error()))
			return "the test history could not be read"
		}
		if tests != nil {
			break
		}
	}
	if tests == nil {
		return "the job has no earlier complete run to compare the report with"
	}
	for _, c := range b.cases {
		delete(tests, testID{c.Suite, c.Class, c.Name})
	}
	for id := range tests {
		return "a test from the last complete run is missing from the report: " + strings.TrimSpace(id.class+" "+id.name)
	}
	// Stored history can be capped or pruned, the total is not.
	if b.rep.Total < total {
		return fmt.Sprintf("the report has %d tests, the last complete run had %d", b.rep.Total, total)
	}
	return ""
}

// judgeMutes decides, from this job's reports, whether muted tests are its only failures.
func (jr *jobRun) judgeMutes(ctx context.Context, b *reportBuilder) {
	if !jr.mute.eligible || !jr.mute.failed {
		return
	}
	mutes := jr.activeTestMutes(ctx)
	if len(mutes) == 0 {
		return
	}
	muted, why := muteRefusal(jr.mute.exit, b, testHistoryKey(jr.jd, jr.row.Key, jr.row.MatrixJSON), mutes)
	if why == "" {
		why = jr.incompleteReport(ctx, b)
	}
	if why != "" {
		jr.logJob("muted tests are not applied: " + why)
		return
	}
	jr.mute.names, b.rep.Muted = muted, muted
}

// mutedPassReason is the job reason of a pass that only muting made possible.
func mutedPassReason(names []string) string {
	const shown = 5
	list := strings.Join(names[:min(shown, len(names))], ", ")
	if extra := len(names) - shown; extra > 0 {
		list += fmt.Sprintf(" and %d more", extra)
	}
	return fmt.Sprintf("passed because %d muted test failure(s) were excused: %s", len(names), list)
}
