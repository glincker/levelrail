package pipeline

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// EnvLocalMaxWorkspace caps the bytes of the working tree copied into a job.
	EnvLocalMaxWorkspace = "APP_RUN_LOCAL_MAX_WORKSPACE_BYTES"
	// DefaultLocalMaxWorkspace applies when EnvLocalMaxWorkspace is unset.
	DefaultLocalMaxWorkspace = 2 << 30
	// MinLocalSecretLen is the shortest value that can be masked.
	MinLocalSecretLen = 3

	localArtifactMax    = 1 << 30
	localMaxEntries     = 100000
	localPoll           = 100 * time.Millisecond
	localCleanupTimeout = time.Minute
	// StatusSucceeded is the report status of a run that passed.
	LocalSucceeded = store.PipelineStatusSucceeded
)

// ConnectLocalDocker opens the local LocalDocker daemon.
func ConnectLocalDocker() (LocalDocker, error) { return docker.NewClient() }

// LocalOptions describes one local run of a planned
type LocalOptions struct {
	Plan            *LocalPlan
	Inputs, Secrets map[string]string
	Tree            LocalTree
	MaxBytes        int64
	App, Ref, SHA   string
	// Logs receives job output, Errs warnings and cancel notices.
	Logs, Errs io.Writer
	// Signals cancels the run: once keeps finally steps, twice stops them.
	Signals <-chan os.Signal
}

// LocalStep is one step of the report.
type LocalStep struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
}

// LocalJob is one job of the report.
type LocalJob struct {
	Job    string      `json:"job"`
	Status string      `json:"status"`
	Reason string      `json:"reason,omitempty"`
	Steps  []LocalStep `json:"steps"`
}

// LocalReport is the outcome of a local run.
type LocalReport struct {
	Status string     `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Jobs   []LocalJob `json:"jobs"`
	// Interrupted reports a run cancelled by a signal.
	Interrupted bool `json:"interrupted,omitempty"`
}

// RunLocal executes the plan and removes everything it created. A non-nil error
// with a report means only the cleanup was incomplete.
func RunLocal(ctx context.Context, d LocalDocker, o LocalOptions) (*LocalReport, error) {
	// ref: f5748cf61c2e
	artifactDir, err := os.MkdirTemp("", "run-local-artifacts-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(artifactDir) }()
	artifacts, err := NewArtifactStore(artifactDir, ArtifactLimits{
		MaxBytes: localArtifactMax, MaxRunBytes: localArtifactMax,
		MaxUnpackedBytes: localArtifactMax, MaxEntries: localMaxEntries, Retention: time.Hour,
	})
	if err != nil {
		return nil, err
	}
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	session := "runlocal-" + hex.EncodeToString(random)
	rt := newLocalRuntime(d, session)
	rt.copyTree = func(ctx context.Context, id, jobKey string) error {
		name, _, _ := strings.Cut(jobKey, "[")
		if jd := o.Plan.Def.Jobs[name]; jd != nil && jd.Checkout != nil && !*jd.Checkout {
			return nil
		}
		return copyLocalTree(ctx, rt, id, o.Tree, o.MaxBytes)
	}
	mask := localSecretReplacer(o.Secrets)
	st := &localStore{onLine: func(l store.PipelineLogLine) {
		line := strings.Replace(l.Line, "no repository source configured, skipping checkout", "using a scratch copy of "+o.Tree.Root, 1)
		_, _ = fmt.Fprintf(o.Logs, "%s | %s\n", l.JobKey, mask.Replace(line))
	}}
	var ids int
	engine := New(Config{
		Store: st, Runtime: func(string) (Runtime, error) { return rt, nil }, Services: rt,
		Secrets: localSecretMap(o.Secrets), Artifacts: artifacts, NamePrefix: session, InstanceID: session,
		Logger: slog.New(slog.NewTextHandler(o.Errs, &slog.HandlerOptions{Level: slog.LevelWarn})),
		NewID:  func() string { ids++; return fmt.Sprintf("%s%02d", hex.EncodeToString(random), ids) },
		RunEnv: func(context.Context, store.PipelineRun) map[string]string {
			return map[string]string{"PIPELINE_LOCAL": "true"}
		},
	})
	inputsJSON, _ := json.Marshal(o.Inputs)
	run, err := st.CreatePipelineRun(ctx, store.PipelineRun{
		ID: session, PipelineID: session, AppName: o.App, TriggerKind: TriggerManual, TriggerActor: "local",
		Ref: o.Ref, CommitSHA: o.SHA, InputsJSON: string(inputsJSON), Definition: o.Plan.YAML, CreatedAt: time.Now(),
	})
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(o.Logs, "local run %s, jobs in order: %s\n", session, strings.Join(o.Plan.Jobs, ", "))

	interrupted := driveLocal(ctx, engine, st, run.ID, o.Signals, o.Errs)

	engine.Close()
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), localCleanupTimeout)
	defer cancel()
	cleanupErr := rt.sweep(cleanupCtx)
	report := localReport(ctx, st, mask)
	report.Interrupted = interrupted
	if cleanupErr != nil {
		cleanupErr = fmt.Errorf("cleanup was incomplete, look for the label %s=%s: %s", LocalSessionLabel, session, mask.Replace(cleanupErr.Error()))
	}
	return &report, cleanupErr
}

type localSecretMap map[string]string

func (l localSecretMap) Resolve(_ context.Context, _, key string) (string, error) {
	v, ok := l[key]
	if !ok {
		return "", fmt.Errorf("secret %q was not provided with --env-file or --secret", key)
	}
	return v, nil
}

// localSecretReplacer masks each value and, for multiline values, each of its lines.
func localSecretReplacer(values map[string]string) *strings.Replacer {
	var parts []string
	for _, v := range values {
		for _, p := range append([]string{v}, strings.Split(v, "\n")...) {
			if p = strings.TrimRight(p, "\r"); len(p) >= MinLocalSecretLen {
				parts = append(parts, p)
			}
		}
	}
	// Longest first so a short value cannot split one that contains it.
	sort.Slice(parts, func(i, j int) bool { return len(parts[i]) > len(parts[j]) })
	pairs := make([]string, 0, 2*len(parts))
	for _, p := range parts {
		pairs = append(pairs, p, "***")
	}
	return strings.NewReplacer(pairs...)
}

// driveLocal ticks the engine until the run ends. The first signal cancels the
// run (finally steps still run), a second one stops those too.
func driveLocal(ctx context.Context, engine *Engine, st *localStore, runID string, signals <-chan os.Signal, stderr io.Writer) (interrupted bool) {
	tick := time.NewTicker(localPoll)
	defer tick.Stop()
	for {
		if err := engine.Tick(ctx); err != nil {
			_, _ = fmt.Fprintf(stderr, "run-local: %v\n", err)
			return true
		}
		if run, _ := st.GetPipelineRun(ctx, runID); store.IsPipelineTerminal(run.Status) {
			engine.Wait()
			return interrupted
		}
		select {
		case <-signals:
			interrupted = true
			_, _ = fmt.Fprintln(stderr, "run-local: cancelling (interrupt again to skip finally steps)")
			if err := engine.Cancel(ctx, runID); err != nil {
				_, _ = fmt.Fprintf(stderr, "run-local: %v\n", err)
				return true
			}
		case <-tick.C:
		}
	}
}

func localReport(ctx context.Context, st *localStore, mask *strings.Replacer) LocalReport {
	run, _ := st.GetPipelineRun(ctx, "")
	jobs, _ := st.ListPipelineJobs(ctx, "")
	slices.SortStableFunc(jobs, func(a, b store.PipelineJob) int {
		switch {
		case a.StartedAt == nil || b.StartedAt == nil:
			return 0
		default:
			return a.StartedAt.Compare(*b.StartedAt)
		}
	})
	out := LocalReport{Status: run.Status, Reason: mask.Replace(run.Reason), Jobs: []LocalJob{}}
	for _, j := range jobs {
		job := LocalJob{Job: j.Key, Status: j.Status, Reason: mask.Replace(j.Reason), Steps: []LocalStep{}}
		for _, s := range j.Steps {
			job.Steps = append(job.Steps, LocalStep{Name: mask.Replace(s.Name), Status: s.Status, Reason: mask.Replace(s.Reason), ExitCode: s.ExitCode})
		}
		out.Jobs = append(out.Jobs, job)
	}
	return out
}
