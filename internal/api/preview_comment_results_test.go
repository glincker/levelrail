package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewCommentShowsTestResults(t *testing.T) {
	ctx := context.Background()
	rt, secret, builder, gh := setUpPreviewAppWithGitHubNotifications(t, true)
	db := builder.db
	rt.pipelineStore = db
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	body := func() string { return gh.prComments.comments[0].Body }
	if strings.Contains(body(), "**Tests:**") {
		t.Fatalf("results shown before any run: %s", body())
	}

	finish := func(id, pipelineID, sha string, rep store.PipelineTestReport) {
		t.Helper()
		if _, err := db.SavePipeline(ctx, store.Pipeline{ID: pipelineID, AppName: "web", Name: pipelineID, YAML: "jobs: {}", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: id, PipelineID: pipelineID, AppName: "web", TriggerKind: pipeline.TriggerPullRequest, CommitSHA: sha, Definition: "jobs: {}", CreatedAt: time.Now().UTC(), PRNumber: 42}); err != nil {
			t.Fatal(err)
		}
		rep.RunID, rep.JobKey, rep.CreatedAt = id, "test", time.Now().UTC()
		if err := db.SavePipelineTestReport(ctx, rep); err != nil {
			t.Fatal(err)
		}
		rt.syncPipelineProgress(ctx, id)
		if strings.Contains(body(), "999") {
			t.Fatalf("unfinished run counted: %s", body())
		}
		if err := db.SetPipelineRunStatus(ctx, id, store.PipelineStatusFailed, "", nil, nil); err != nil {
			t.Fatal(err)
		}
		rt.syncPipelineProgress(ctx, id)
	}
	secretCase := []store.PipelineTestFailure{{Name: "leaky_name", Message: "leaky_message"}}
	finish("r1", "unit", "sha1", store.PipelineTestReport{Total: 10, Failed: 2, Failures: secretCase, Coverage: &store.PipelineCoverage{LinesCovered: 50, LinesTotal: 100}})
	finish("r2", "e2e", "sha1", store.PipelineTestReport{Total: 5, Skipped: 1, Coverage: &store.PipelineCoverage{LinesCovered: 100, LinesTotal: 100}})
	finish("r3", "unit", "other", store.PipelineTestReport{Total: 7})

	got := body()
	want := previewTestsPrefix + "15 tests, 2 failed, 0 errors, 1 skipped\n" + previewCoveragePrefix + "75.0% of lines\n" + previewUpdatedPrefix
	if !strings.Contains(got, want) || strings.Count(got, previewTestsPrefix) != 1 || !strings.Contains(got, "- **Status:** ready\n") {
		t.Fatalf("results missing or repeated: %s", got)
	}
	if strings.Contains(got, "leaky") || len(gh.prComments.comments) != 1 {
		t.Fatalf("test text leaked or a second comment was posted: %+v", gh.prComments.comments)
	}

	p, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	rt.upsertPreviewComment(ctx, *gs, p, previewCommentReady, "")
	if !strings.Contains(body(), want) {
		t.Fatalf("a redeploy dropped the results: %s", body())
	}
	rt.upsertPreviewComment(ctx, *gs, p, previewCommentBuilding, "")
	if _, ok := withPreviewTestLines(body(), nil); ok {
		t.Fatal("a building comment must be left to the deploy")
	}
}
