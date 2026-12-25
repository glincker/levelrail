package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

type fakeAzureStatus struct {
	commit, pulls []azuredevops.Status
	commitErr     error
	pullErr       error
}

func (f *fakeAzureStatus) CreateCommitStatus(_ context.Context, _, _, _, _ string, s azuredevops.Status) error {
	f.commit = append(f.commit, s)
	return f.commitErr
}

func (f *fakeAzureStatus) CreatePullRequestStatuses(_ context.Context, _, _, _, _ string, s azuredevops.Status, _ gitprovider.ListOptions) error {
	f.pulls = append(f.pulls, s)
	return f.pullErr
}

func TestAzurePostStatus(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name               string
		state              string
		commitErr, pullErr error
		want               azuredevops.StatusState
		pulls              int
	}{
		{name: "pending", state: pipeline.ReportPending, want: azuredevops.StatusPending, pulls: 1},
		{name: "success", state: pipeline.ReportSuccess, want: azuredevops.StatusSucceeded, pulls: 1},
		{name: "failure", state: pipeline.ReportFailure, want: azuredevops.StatusFailed, pulls: 1},
		{name: "error", state: pipeline.ReportError, want: azuredevops.StatusError, pulls: 1},
		{name: "commit refused", state: pipeline.ReportSuccess, commitErr: boom, want: azuredevops.StatusSucceeded},
		{name: "pull request refused", state: pipeline.ReportSuccess, pullErr: boom, want: azuredevops.StatusSucceeded, pulls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeAzureStatus{commitErr: tc.commitErr, pullErr: tc.pullErr}
			f := &forge{kind: forgeAzureDevOps, azure: fake}
			err := f.postStatus(context.Background(), "abc", tc.state, "https://lr.example", "d", "levelrail/deploy/shop")
			if want := tc.commitErr != nil || tc.pullErr != nil; errors.Is(err, boom) != want {
				t.Fatalf("err = %v", err)
			}
			if len(fake.commit) != 1 || fake.commit[0].State != tc.want || len(fake.pulls) != tc.pulls {
				t.Fatalf("commit = %+v, pulls = %d", fake.commit, len(fake.pulls))
			}
		})
	}
}

type azureStatusForgeFake struct {
	AzureDevOpsClient
	*fakeAzureStatus
}

type bitbucketForgeFake struct{ *fakeBitbucketAppClient }

func (bitbucketForgeFake) CompareChangedFiles(context.Context, string, string, string, string) ([]string, error) {
	return nil, nil
}

func (bitbucketForgeFake) PullRequestChangedFiles(context.Context, string, string, int) ([]string, error) {
	return nil, nil
}

func TestResolveStatusForge_ConnectionOnlyForInstanceSources(t *testing.T) {
	for _, tc := range []struct{ kind, provider, host, repoURL string }{
		{forgeAzureDevOps, gitProviderAzureDevOps, "dev.azure.com/acme", "https://dev.azure.com/acme/Shop/_git/app"},
		{forgeGitLab, gitProviderGitLab, "gitlab.example.com", "https://gitlab.example.com/org/web.git"},
		{forgeGitea, gitProviderGitea, "git.example.com", "https://git.example.com/org/web.git"},
		{forgeGitea, gitProviderForgejo, "forgejo.example.com", "https://forgejo.example.com/org/web.git"},
		{forgeBitbucket, gitProviderBitbucket, "bitbucket.org", "https://bitbucket.org/org/web.git"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			rt, db := newGitConnTestRouter(t, authorizedConnSecrets(t, tc.provider))
			rt.azureDevOpsClient = azureStatusForgeFake{rt.azureDevOpsClient, &fakeAzureStatus{}}
			rt.gitlabAppClient = gitlabForgeFake{&fakeGitLabAppClient{}}
			rt.giteaAppClient = forgeCapableGitea{&fakeGiteaAppClient{}}
			rt.bitbucketAppClient = bitbucketForgeFake{&fakeBitbucketAppClient{}}
			conn := seedProviderConn(t, db, tc.provider, "https://"+tc.host, "cid")
			for _, c := range []struct {
				name    string
				ctx     context.Context
				appAuth bool
				connID  string
				want    bool
			}{
				{"instance source, host match", context.Background(), true, "", true},
				{"instance source, recorded connection", context.Background(), true, conn.ID, true},
				{"instance caller", instanceScopedCtx(), true, "", true},
				{"team source, host match", context.Background(), false, "", false},
				{"team source, recorded connection", context.Background(), false, conn.ID, false},
				{"team caller", teamScopedCtx(), true, "", false},
			} {
				f, err := rt.resolveStatusForge(c.ctx, &store.GitSource{RepoURL: tc.repoURL, ConnectionID: c.connID, AppAuth: c.appAuth})
				if c.want && (err != nil || f.kind != tc.kind || f.token != "at-1") {
					t.Errorf("%s: forge = %+v, err = %v, want %s", c.name, f, err, tc.kind)
				}
				if !c.want && !errors.Is(err, errNoForge) {
					t.Errorf("%s: forge = %+v, err = %v, want errNoForge", c.name, f, err)
				}
			}
		})
	}
}
