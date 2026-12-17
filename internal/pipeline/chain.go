package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/store"
)

// DefaultMaxChainDepth applies when no settings reader is wired.
const DefaultMaxChainDepth = 5

const chainContentType = "application/json; source=pipeline"

// Upstream records which run started a pipeline triggered run.
type Upstream struct {
	RunID      string `json:"upstream_run_id"`
	Pipeline   string `json:"upstream_pipeline"`
	PipelineID string `json:"upstream_pipeline_id"`
	Depth      int    `json:"depth"`
}

// UpstreamOf returns the run that started r. Only engine started runs count,
// since a webhook caller controls its own payload and content type.
func UpstreamOf(r store.PipelineRun) (Upstream, bool) {
	// ref: 34c8c3b6f976
	var u Upstream
	if r.TriggerKind != TriggerPipeline || json.Unmarshal([]byte(r.TriggerPayload), &u) != nil || u.RunID == "" {
		return Upstream{}, false
	}
	return u, true
}

func (e *Engine) maxChainDepth(ctx context.Context) int {
	if f := e.cfg.MaxChainDepth; f != nil {
		return f(ctx)
	}
	return DefaultMaxChainDepth
}

// startDownstream starts the pipelines of the same owner that listen for this
// result. Listing by owner key is what keeps a trigger from crossing owners.
func (e *Engine) startDownstream(ctx context.Context, run store.PipelineRun, status string) {
	if (status != store.PipelineStatusSucceeded && status != store.PipelineStatusFailed) || run.AppName == "" {
		return
	}
	warn := func(msg string, err error) {
		e.cfg.Logger.Warn("pipeline: "+msg, slog.String("run_id", run.ID), slog.String("error", err.Error()))
	}
	src, err := e.cfg.Store.GetPipeline(ctx, run.PipelineID)
	if err != nil {
		warn("read upstream pipeline failed", err)
		return
	}
	pipes, err := e.cfg.Store.ListPipelines(ctx, run.AppName)
	if err != nil {
		warn("list downstream pipelines failed", err)
		return
	}
	prev, _ := UpstreamOf(run)
	next := Upstream{RunID: run.ID, Pipeline: src.Name, PipelineID: src.ID, Depth: prev.Depth + 1}
	payload, _ := json.Marshal(next)
	isolation, prNumber := InheritedTrust(run)
	ev := Event{Kind: TriggerPipeline}
	for _, p := range pipes {
		if !p.Enabled || p.ID == run.PipelineID || p.AppName != run.AppName {
			continue
		}
		def, issues := Validate([]byte(p.YAML))
		if len(issues) > 0 || !def.On.Pipeline.accepts(src.Name, status) {
			continue
		}
		if limit := e.maxChainDepth(ctx); next.Depth > limit {
			e.logTrigger(ctx, p.AppName, p.Name, ev, run.Ref, run.CommitSHA, store.TriggerSkipped,
				fmt.Sprintf("chain after %q is longer than the pipelines.max_chain_depth setting (%d)", src.Name, limit), "")
			continue
		}
		started, err := e.Start(ctx, p, StartOptions{
			Trigger: TriggerPipeline, Actor: "pipeline:" + src.Name, Ref: run.Ref, SHA: run.CommitSHA,
			Payload: payload, PayloadContentType: chainContentType,
			Isolation: isolation, PRNumber: prNumber,
		})
		if err != nil {
			e.logTrigger(ctx, p.AppName, p.Name, ev, run.Ref, run.CommitSHA, store.TriggerSkipped, err.Error(), "")
			warn("start downstream pipeline failed", err)
			continue
		}
		e.logTrigger(ctx, p.AppName, p.Name, ev, run.Ref, run.CommitSHA, store.TriggerStarted,
			fmt.Sprintf("%q %s", src.Name, status), started.ID)
	}
}

func (t *UpstreamTrigger) accepts(name, status string) bool {
	if t == nil || !slices.Contains(t.Pipelines, name) {
		return false
	}
	if len(t.Status) == 0 {
		return status == store.PipelineStatusSucceeded
	}
	return slices.Contains(t.Status, status)
}

// UnknownUpstreams warns about on.pipeline names that match none of known,
// the pipeline names of the same owner. It is a warning since order of saving is free.
func UnknownUpstreams(data []byte, def *Definition, known []string) []Issue {
	if def == nil || def.On.Pipeline == nil {
		return nil
	}
	var root yaml.Node
	_ = yaml.NewDecoder(bytes.NewReader(data)).Decode(&root)
	var out []Issue
	for _, name := range def.On.Pipeline.Pipelines {
		if !slices.Contains(known, name) {
			path := "on.pipeline.pipelines"
			out = append(out, Issue{Path: path, Line: lineFor(&root, strings.Split(path, ".")), Severity: SeverityWarning, Rule: path,
				Message: fmt.Sprintf("no pipeline named %q here yet", name)})
		}
	}
	return out
}
