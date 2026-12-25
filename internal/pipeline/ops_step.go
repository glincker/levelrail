package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// OpsActions run the managed operations behind the backup, run-job and release steps.
// *api.Router satisfies it, reusing the backup and one-off job services.
type OpsActions interface {
	// Backup runs one backup of a managed database and returns its history ID.
	Backup(ctx context.Context, database, targetID, label string, log func(line string)) (id string, err error)
	// RunJob runs a one-off command against an app and waits for it to succeed.
	RunJob(ctx context.Context, app string, command []string, log func(line string)) error
	// DraftRelease creates a draft release on the app's own repository and returns its link. It never publishes.
	DraftRelease(ctx context.Context, req ReleaseRequest, log func(line string)) (link string, err error)
	// AuthorizeSaved refuses a run nobody is calling interactively unless
	// whoever saved p still holds the abilities its privileged steps need, on
	// the same resources.
	AuthorizeSaved(ctx context.Context, p store.Pipeline, steps Privileged) error
	// AuthorizeSecretRefs refuses project secrets unless whoever saved p may still read them.
	AuthorizeSecretRefs(ctx context.Context, p store.Pipeline) error
}

// checkGrant re-checks saved authority for triggers with no caller behind them.
// Pull request runs never execute privileged steps.
func (e *Engine) checkGrant(ctx context.Context, run store.PipelineRun, def *Definition) error {
	switch run.TriggerKind {
	case TriggerManual, TriggerAPI, TriggerPullRequest:
		return nil
	}
	steps := PrivilegedSteps(def, run.AppName)
	if steps.Empty() || e.cfg.Ops == nil {
		return nil
	}
	p, err := e.cfg.Store.GetPipeline(ctx, run.PipelineID)
	if err != nil {
		return fmt.Errorf("load pipeline: %w", err)
	}
	return e.cfg.Ops.AuthorizeSaved(ctx, p, steps)
}

// opsLiteralKeys are never interpolated: run inputs must not choose what a privileged step acts on.
var opsLiteralKeys = []string{"database", "target", "label", "app", "command"}

func (jr *jobRun) execOpsStep(ctx context.Context, k int, p plannedStep, step Step) error {
	// ref: d1b930522e58
	ops := jr.e.cfg.Ops
	if ops == nil {
		return errors.New("backup and run-job steps are not configured on this control plane")
	}
	if untrustedRun(jr.run) {
		return fmt.Errorf("%s steps do not run for pull request or held runs", p.Kind)
	}
	for _, key := range opsLiteralKeys {
		if strings.Contains(step.With[key], "${{") {
			return fmt.Errorf("with.%s must be a literal value", key)
		}
	}
	logf := func(line string) { jr.sink.Line(k, "stdout", line) }
	if p.Kind == KindBackup {
		id, err := ops.Backup(ctx, step.With["database"], step.With["target"], step.With["label"], logf)
		if err != nil {
			return fmt.Errorf("backup %s: %w", step.With["database"], err)
		}
		jr.setOutput("backup_id", id)
		if step.ID != "" {
			jr.setOutput("steps."+step.ID+".backup_id", id)
		}
		return nil
	}
	app := firstNonEmpty(step.With["app"], jr.run.AppName)
	if err := ops.RunJob(ctx, app, []string{"sh", "-c", step.With["command"]}, logf); err != nil {
		return fmt.Errorf("run job on %s: %w", app, err)
	}
	return nil
}
