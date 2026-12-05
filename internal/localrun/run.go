// Package localrun drives the server's pipeline engine against the local
// Docker daemon, with an in-memory store and a scratch copy of the working tree.
package localrun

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
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// EnvMaxWorkspace caps the bytes of the working tree copied into a job.
	EnvMaxWorkspace = "APP_RUN_LOCAL_MAX_WORKSPACE_BYTES"
	// DefaultMaxWorkspace applies when EnvMaxWorkspace is unset.
	DefaultMaxWorkspace = 2 << 30
	// MinSecretLen is the shortest value that can be masked.
	MinSecretLen = 3

	defaultArtifactMax = 1 << 30
	defaultMaxEntries  = 100000
	pollInterval       = 100 * time.Millisecond
	cleanupTimeout     = time.Minute
	// StatusSucceeded is the report status of a run that passed.
	StatusSucceeded = store.PipelineStatusSucceeded
)

// Connect opens the local Docker daemon.
func Connect() (Docker, error) { return docker.NewClient() }

// Options describes one local run of a planned pipeline.
type Options struct {
	Plan            *pipeline.LocalPlan
	Inputs, Secrets map[string]string
	Tree            Tree
	MaxBytes        int64
	App, Ref, SHA   string
	// Logs receives job output, Errs warnings and cancel notices.
	Logs, Errs io.Writer
	// Signals cancels the run: once keeps finally steps, twice stops them.
	Signals <-chan os.Signal
}

// Step is one step of the report.
type Step struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
}

// Job is one job of the report.
type Job struct {
	Job    string `json:"job"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Steps  []Step `json:"steps"`
}

// Report is the outcome of a local run.
type Report struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Jobs   []Job  `json:"jobs"`
	// Interrupted reports a run cancelled by a signal.
	Interrupted bool `json:"interrupted,omitempty"`
}

// Run executes the plan and removes everything it created. A non-nil error
// with a report means only the cleanup was incomplete.
func Run(ctx context.Context, d Docker, o Options) (*Report, error) {
	artifactDir, err := os.MkdirTemp("", "run-local-artifacts-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(artifactDir) }()
	artifacts, err := pipeline.NewArtifactStore(artifactDir, pipeline.ArtifactLimits{
		MaxBytes: defaultArtifactMax, MaxRunBytes: defaultArtifactMax,
		MaxUnpackedBytes: defaultArtifactMax, MaxEntries: defaultMaxEntries, Retention: time.Hour,
	})
	if err != nil {
		return nil, err
	}
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	session := "runlocal-" + hex.EncodeToString(random)
	rt := newRuntime(d, session)
	rt.copyTree = func(ctx context.Context, id, jobKey string) error {
		name, _, _ := strings.Cut(jobKey, "[")
		if jd := o.Plan.Def.Jobs[name]; jd != nil && jd.Checkout != nil && !*jd.Checkout {
			return nil
		}
		return copyWorkingTree(ctx, rt, id, o.Tree, o.MaxBytes)
	}
	mask := secretReplacer(o.Secrets)
	st := &memStore{onLine: func(l store.PipelineLogLine) {
		line := strings.Replace(l.Line, "no repository source configured, skipping checkout", "using a scratch copy of "+o.Tree.Root, 1)
		_, _ = fmt.Fprintf(o.Logs, "%s | %s\n", l.JobKey, mask.Replace(line))
	}}
	var ids int
	engine := pipeline.New(pipeline.Config{
		Store: st, Runtime: func(string) (pipeline.Runtime, error) { return rt, nil }, Services: rt,
		Secrets: secretMap(o.Secrets), Artifacts: artifacts, NamePrefix: session, InstanceID: session,
		Logger: slog.New(slog.NewTextHandler(o.Errs, &slog.HandlerOptions{Level: slog.LevelWarn})),
		NewID:  func() string { ids++; return fmt.Sprintf("%s%02d", hex.EncodeToString(random), ids) },
		RunEnv: func(context.Context, store.PipelineRun) map[string]string {
			return map[string]string{"PIPELINE_LOCAL": "true"}
		},
	})
	inputsJSON, _ := json.Marshal(o.Inputs)
	run, err := st.CreatePipelineRun(ctx, store.PipelineRun{
		ID: session, PipelineID: session, AppName: o.App, TriggerKind: pipeline.TriggerManual, TriggerActor: "local",
		Ref: o.Ref, CommitSHA: o.SHA, InputsJSON: string(inputsJSON), Definition: o.Plan.YAML, CreatedAt: time.Now(),
	})
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(o.Logs, "local run %s, jobs in order: %s\n", session, strings.Join(o.Plan.Jobs, ", "))

	interrupted := drive(ctx, engine, st, run.ID, o.Signals, o.Errs)

	engine.Close()
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	cleanupErr := rt.sweep(cleanupCtx)
	report := buildReport(ctx, st, mask)
	report.Interrupted = interrupted
	if cleanupErr != nil {
		cleanupErr = fmt.Errorf("cleanup was incomplete, look for the label %s=%s: %s", SessionLabel, session, mask.Replace(cleanupErr.Error()))
	}
	return &report, cleanupErr
}

type secretMap map[string]string

func (l secretMap) Resolve(_ context.Context, _, key string) (string, error) {
	v, ok := l[key]
	if !ok {
		return "", fmt.Errorf("secret %q was not provided with --env-file or --secret", key)
	}
	return v, nil
}

// secretReplacer masks each value and, for multiline values, each of its lines.
func secretReplacer(values map[string]string) *strings.Replacer {
	var parts []string
	for _, v := range values {
		for _, p := range append([]string{v}, strings.Split(v, "\n")...) {
			if p = strings.TrimRight(p, "\r"); len(p) >= MinSecretLen {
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

// drive ticks the engine until the run ends. The first signal cancels the
// run (finally steps still run), a second one stops those too.
func drive(ctx context.Context, engine *pipeline.Engine, st *memStore, runID string, signals <-chan os.Signal, stderr io.Writer) (interrupted bool) {
	tick := time.NewTicker(pollInterval)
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

func buildReport(ctx context.Context, st *memStore, mask *strings.Replacer) Report {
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
	out := Report{Status: run.Status, Reason: mask.Replace(run.Reason), Jobs: []Job{}}
	for _, j := range jobs {
		job := Job{Job: j.Key, Status: j.Status, Reason: mask.Replace(j.Reason), Steps: []Step{}}
		for _, s := range j.Steps {
			job.Steps = append(job.Steps, Step{Name: mask.Replace(s.Name), Status: s.Status, Reason: mask.Replace(s.Reason), ExitCode: s.ExitCode})
		}
		out.Jobs = append(out.Jobs, job)
	}
	return out
}
