package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestCommitStatusDeploymentPostsPendingThenResult(t *testing.T) {
	tests := []struct {
		kind, path, pending, done string
	}{
		{forgeGitea, "/api/v1/repos/o/r/statuses/abc", "pending", "failure"},
		{forgeBitbucket, "/repositories/ws/repo/commit/abc/statuses/build", "INPROGRESS", "FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.kind, func(t *testing.T) {
			fs, rt, rows, gh := newDeploymentFixture(t, func(*http.Request) (int, map[string]string, string) {
				return 201, nil, `{}`
			})
			d := rt.beginOnCommitStatus(context.Background(), forgeFor(tc.kind, gh.instanceURL), "web", "abc", forgeEnvProduction, "")
			d.finish(context.Background(), githubapp.DeploymentFailure, "deploy failed")
			if len(fs.calls) != 2 || fs.calls[0].Path != tc.path || fs.calls[0].Body["state"] != tc.pending || fs.calls[1].Body["state"] != tc.done {
				t.Fatalf("calls = %+v", fs.calls)
			}
			if got := rows.rows[d.rec.ID]; got.State != "failure" || got.Warning != "" {
				t.Fatalf("row = %+v", got)
			}
		})
	}
}

// forgeCapableGitea adds the diff methods the shared fake lacks, so resolveForge accepts it.
type forgeCapableGitea struct{ *fakeGiteaAppClient }

func (forgeCapableGitea) CompareChangedFiles(context.Context, string, string, string, string, string) ([]string, error) {
	return nil, nil
}

func (forgeCapableGitea) PullRequestChangedFiles(context.Context, string, string, string, int) ([]string, error) {
	return nil, nil
}

func TestManualBuildReportsOnlyTheAppsOwnRepo(t *testing.T) {
	rt, _, _, gitea := setUpPreviewAppWithGiteaNotifications(t, false)
	db, ok := rt.apps.(*store.DB)
	if !ok {
		t.Fatal("test router is not backed by the store")
	}
	rt.SetForgeDeployments(db)
	rt.giteaAppClient = forgeCapableGitea{gitea}
	rt.fetch = newFakeFetchWithCommits(t.TempDir(), "sha-a", "sha-b").fetch
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{"https://git.example.com/org/other.git", "https://git.example.com/org/web.git"} {
		run := rt.beginManualBuild(context.Background(), *svc, deploy.Request{ServiceName: "web", ImageRepo: "web"}, spec.BuildDockerfile, store.DeployAttemptSourceManual, "", "", false)
		run.repoURL, run.ref = repo, "main"
		rt.runManualBuild(run)
	}
	if len(gitea.statusCalls) != 2 || gitea.statusCalls[0].sha != "sha-b" || gitea.statusCalls[1].state != giteaapp.CommitStatusSuccess {
		t.Fatalf("status calls = %+v, want pending then success for the app's own repo only", gitea.statusCalls)
	}
}
