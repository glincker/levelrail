package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// countingGitSources records lookups so a test can tell whether the reporter went past its gates.
type countingGitSources struct {
	GitSourceStore
	gets int
}

func (c *countingGitSources) GetGitSource(context.Context, string) (*store.GitSource, error) {
	c.gets++
	return nil, store.ErrGitSourceNotFound
}

func TestPipelinePostCommitStatusSetting(t *testing.T) {
	rt, db := newTestRouter(t)
	env := map[string]string{}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	src := &countingGitSources{}
	rt.gitSources = src
	rep := rt.PipelineStatusReporter()
	req := pipeline.ReportRequest{App: "web", SHA: "abc", State: pipeline.ReportPending}

	if _, err := rep.ReportRun(context.Background(), req); !errors.Is(err, pipeline.ErrNoReportTarget) || src.gets != 1 {
		t.Fatalf("default: err = %v, lookups = %d, want the reporter to look up the git source and find none", err, src.gets)
	}

	env["APP_PIPELINE_POST_COMMIT_STATUS"] = "false"
	if _, err := rep.ReportRun(context.Background(), req); !errors.Is(err, pipeline.ErrNoReportTarget) || src.gets != 1 {
		t.Fatalf("setting off: err = %v, lookups = %d, want no lookup and nothing posted", err, src.gets)
	}

	env["APP_PIPELINE_POST_COMMIT_STATUS"] = "true"
	if _, err := rep.ReportRun(context.Background(), req); !errors.Is(err, pipeline.ErrNoReportTarget) || src.gets != 2 {
		t.Fatalf("setting back on: err = %v, lookups = %d, want the lookup to resume", err, src.gets)
	}
}
