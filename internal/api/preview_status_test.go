package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewCommitStatus_AlwaysFinishes(t *testing.T) {
	ctx := context.Background()
	old := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
	seed := func(t *testing.T, rt *Router, status, reason, updatedAt string) store.PreviewEnvironment {
		t.Helper()
		p := store.PreviewEnvironment{
			ID: "p1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", HeadSHA: "sha1",
			Status: status, StatusReason: reason, CreatedAt: updatedAt, UpdatedAt: updatedAt,
		}
		if err := rt.previewEnvironments.SavePreviewEnvironment(ctx, p); err != nil {
			t.Fatalf("seed preview: %v", err)
		}
		return p
	}
	sweep := func(t *testing.T, rt *Router) {
		t.Helper()
		if _, err := rt.SweepOrphanPreviews(ctx); err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
	webhook := func(body []byte) func(*testing.T, *Router, string) {
		return func(_ *testing.T, rt *Router, secret string) { sendPullRequestWebhook(rt, secret, body) }
	}

	serve := func(t *testing.T, rt *Router, runtime docker.Runtime, suspended bool) {
		t.Helper()
		rt.execRuntime = func(string) (docker.Runtime, error) { return runtime, nil }
		if err := rt.apps.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42", Image: "img:1"}); err != nil {
			t.Fatalf("seed service: %v", err)
		}
		if suspended {
			if err := rt.apps.UpdateServiceSuspended(ctx, "web-pr-42", true); err != nil {
				t.Fatalf("suspend: %v", err)
			}
		}
	}
	settle := func(t *testing.T, rt *Router, p store.PreviewEnvironment) {
		t.Helper()
		if err := rt.settleStartingPreview(ctx, p, time.Now()); err != nil {
			t.Fatalf("settle: %v", err)
		}
	}

	type want struct {
		sha, text string
		state     githubapp.CommitStatusState
	}
	failure, pending := githubapp.CommitStatusFailure, githubapp.CommitStatusPending
	tests := []struct {
		name string
		run  func(t *testing.T, rt *Router, secret string)
		want []want
	}{
		{"superseded build finishes its own commit only", func(t *testing.T, rt *Router, _ string) {
			p := seed(t, rt, store.PreviewStatusDeploying, "", old)
			p.HeadSHA = "sha0"
			gs, ok := rt.previewStatusSource(ctx, p)
			if !ok {
				t.Fatal("no git source")
			}
			rt.reportSupersededPreview(ctx, gs, p)
		}, []want{{"sha0", previewStatusSupersededText, failure}}},
		{"teardown of a deploying preview", func(t *testing.T, rt *Router, _ string) {
			rt.teardownPreviewRecord(ctx, seed(t, rt, store.PreviewStatusDeploying, "", old))
		}, []want{{"sha1", previewStatusRemovedText, failure}}},
		{"closed while waiting for approval", func(t *testing.T, rt *Router, _ string) {
			rt.teardownPreviewRecord(ctx, seed(t, rt, store.PreviewStatusAwaitingApproval, "", old))
		}, []want{{"sha1", previewStatusUnapprovedText, failure}}},
		{"restart mid build", func(t *testing.T, rt *Router, _ string) {
			seed(t, rt, store.PreviewStatusDeploying, "", old)
			sweep(t, rt)
		}, []want{{"sha1", previewStatusInterruptedText, failure}}},
		{"recent build is left pending", func(t *testing.T, rt *Router, _ string) {
			seed(t, rt, store.PreviewStatusDeploying, "", time.Now().UTC().Format(time.RFC3339Nano))
			sweep(t, rt)
		}, nil},
		{"fork waits for approval", webhook(githubPullRequestBodyFrom("opened", 42, "sha1", "main", "evil/web")),
			[]want{{"sha1", previewStatusAwaitingApprovalText, pending}}},
		{"newer commit replaces an unfinished one", func(t *testing.T, rt *Router, secret string) {
			seed(t, rt, store.PreviewStatusDeploying, "", old)
			webhook(githubPullRequestBody("synchronize", 42, "sha2", "main"))(t, rt, secret)
		}, []want{
			{"sha1", previewStatusSupersededText, failure},
			{"sha2", previewStatusDeployingText, pending},
			{"sha2", "Preview deployed", githubapp.CommitStatusSuccess},
		}},
		{"error output is not published", func(t *testing.T, rt *Router, secret string) {
			rt.gitSourceFetch = func(context.Context, string, string, string) (string, func(), error) {
				return "", nil, errors.New("open /var/lib/secret: denied")
			}
			webhook(githubPullRequestBody("opened", 42, "sha1", "main"))(t, rt, secret)
		}, []want{
			{"sha1", previewStatusDeployingText, pending},
			{"sha1", "Could not fetch the source", failure},
		}},
		{"error output is not in the comment", func(t *testing.T, rt *Router, secret string) {
			rt.gitSourceFetch = func(context.Context, string, string, string) (string, func(), error) {
				return "", nil, errors.New("open /var/lib/secret: denied")
			}
			webhook(githubPullRequestBody("opened", 42, "sha1", "main"))(t, rt, secret)
			client, ok := rt.githubAppClient.(*fakeGitHubAppClient)
			if !ok || len(client.prComments.comments) != 1 {
				t.Fatal("want one pull request comment")
			}
			body := client.prComments.comments[0].Body
			if strings.Contains(body, "/var/lib/secret") || !strings.Contains(body, "Could not fetch the source") {
				t.Errorf("comment = %q, want the public failure text only", body)
			}
		}, []want{
			{"sha1", previewStatusDeployingText, pending},
			{"sha1", "Could not fetch the source", failure},
		}},
		{"container that never starts", func(t *testing.T, rt *Router, _ string) {
			rt.execRuntime = func(string) (docker.Runtime, error) { return &fakeExecAppRuntime{}, nil }
			if err := rt.apps.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42", Image: "img:1"}); err != nil {
				t.Fatalf("seed service: %v", err)
			}
			p := seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old)
			if err := rt.settleStartingPreview(ctx, p, time.Now()); err != nil {
				t.Fatalf("settle: %v", err)
			}
		}, []want{{"sha1", previewStatusNeverStartedText, failure}}},
		{"container that starts late", func(t *testing.T, rt *Router, _ string) {
			up := &fakeExecAppRuntime{inspectState: &docker.ContainerState{Running: true}}
			rt.execRuntime = func(string) (docker.Runtime, error) { return up, nil }
			if err := rt.apps.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42", Image: "img:1"}); err != nil {
				t.Fatalf("seed service: %v", err)
			}
			p := seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old)
			if err := rt.settleStartingPreview(ctx, p, time.Now()); err != nil {
				t.Fatalf("settle: %v", err)
			}
		}, []want{{"sha1", "Preview deployed", githubapp.CommitStatusSuccess}}},
		{"merged before the sweep, serving fine", func(t *testing.T, rt *Router, _ string) {
			serve(t, rt, &fakeExecAppRuntime{inspectState: &docker.ContainerState{Running: true}}, false)
			rt.teardownPreviewRecord(ctx, seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old))
		}, []want{{"sha1", "Preview deployed", githubapp.CommitStatusSuccess}}},
		{"new commit over a serving preview", func(t *testing.T, rt *Router, _ string) {
			serve(t, rt, &fakeExecAppRuntime{inspectState: &docker.ContainerState{Running: true}}, false)
			p := seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old)
			gs, ok := rt.previewStatusSource(ctx, p)
			if !ok {
				t.Fatal("no git source")
			}
			rt.supersedePreviewStatus(ctx, gs, &p, "sha2", "")
		}, []want{{"sha1", "Preview deployed", githubapp.CommitStatusSuccess}}},
		{"stopped by the user gets no verdict", func(t *testing.T, rt *Router, _ string) {
			serve(t, rt, &fakeExecAppRuntime{}, true)
			settle(t, rt, seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old))
		}, nil},
		{"inspect error gets no verdict", func(t *testing.T, rt *Router, _ string) {
			serve(t, rt, &fakeExecAppRuntime{inspectErr: errors.New("node unreachable")}, false)
			settle(t, rt, seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old))
		}, nil},
		{"settled soon after the deploy", func(t *testing.T, rt *Router, _ string) {
			rt.previewStuckAfter = 3 * time.Second
			serve(t, rt, &fakeExecAppRuntime{inspectState: &docker.ContainerState{Running: true}}, false)
			seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, time.Now().UTC().Format(time.RFC3339Nano))
			rt.settlePreviewSoon(ctx, "web", 42)
		}, []want{{"sha1", "Preview deployed", githubapp.CommitStatusSuccess}}},
		{"redeploy during the inspect is kept", func(t *testing.T, rt *Router, _ string) {
			p := seed(t, rt, store.PreviewStatusActive, previewNotRunningMessage, old)
			next := p
			next.HeadSHA, next.UpdatedAt = "sha2", time.Now().UTC().Format(time.RFC3339Nano)
			serve(t, rt, &hookedPreviewRuntime{
				fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{Running: true}},
				onInspect: func() {
					if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, next); err != nil {
						t.Errorf("redeploy: %v", err)
					}
				},
			}, false)
			settle(t, rt, p)
			cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
			if err != nil || cur.HeadSHA != "sha2" {
				t.Errorf("row = %+v, err = %v, want the redeploy kept", cur, err)
			}
		}, nil},
		{"git host calls do not hold the admission lock", func(t *testing.T, rt *Router, secret string) {
			client, ok := rt.githubAppClient.(*fakeGitHubAppClient)
			if !ok {
				t.Fatal("no fake client")
			}
			rt.githubAppClient = &lockProbeGitHubClient{fakeGitHubAppClient: client, t: t, rt: rt}
			seed(t, rt, store.PreviewStatusDeploying, "", old)
			webhook(githubPullRequestBody("synchronize", 42, "sha2", "main"))(t, rt, secret)
		}, []want{
			{"sha1", previewStatusSupersededText, failure},
			{"sha2", previewStatusDeployingText, pending},
			{"sha2", "Preview deployed", githubapp.CommitStatusSuccess},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, secret, _, fake := setUpPreviewAppWithGitHubNotifications(t, true)
			tt.run(t, rt, secret)
			if len(fake.statusCalls) != len(tt.want) {
				t.Fatalf("statuses = %+v, want %+v", fake.statusCalls, tt.want)
			}
			for i, w := range tt.want {
				got := fake.statusCalls[i]
				if got.sha != w.sha || got.state != w.state || !strings.HasPrefix(got.description, w.text) {
					t.Errorf("status %d = %+v, want %+v", i, got, w)
				}
			}
		})
	}
}

// hookedPreviewRuntime runs onInspect while the container inspect is in flight.
type hookedPreviewRuntime struct {
	*fakeExecAppRuntime
	onInspect func()
}

func (h *hookedPreviewRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	h.onInspect()
	return h.fakeExecAppRuntime.InspectByName(ctx, name)
}

// lockProbeGitHubClient fails the test if a status is posted while previewAdmitMu is held.
type lockProbeGitHubClient struct {
	*fakeGitHubAppClient
	t  *testing.T
	rt *Router
}

func (c *lockProbeGitHubClient) CreateCommitStatus(ctx context.Context, instanceURL, token, owner, repo, sha string, state githubapp.CommitStatusState, targetURL, description, statusContext string) error {
	if c.rt.previewAdmitMu.TryLock() {
		c.rt.previewAdmitMu.Unlock()
	} else {
		c.t.Errorf("status for %s posted under previewAdmitMu", sha)
	}
	return c.fakeGitHubAppClient.CreateCommitStatus(ctx, instanceURL, token, owner, repo, sha, state, targetURL, description, statusContext)
}
