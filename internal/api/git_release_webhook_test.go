package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestForgeRelease_TagPushAndReleaseDeployOnce(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const tagObject = "2222222222222222222222222222222222222222"
	release := []byte(`{"object_kind":"release","action":"create","tag":"v1.0.0","commit":{"id":"` + commit + `"}}`)
	push := []byte(`{"object_kind":"tag_push","ref":"refs/tags/v1.0.0","before":"` + zeroGitSHA + `","after":"` + tagObject + `","checkout_sha":"` + commit + `"}`)
	type delivery struct {
		event string
		body  []byte
	}
	for _, order := range [][]delivery{
		{{"Tag Push Hook", push}, {"Release Hook", release}},
		{{"Release Hook", release}, {"Tag Push Hook", push}},
	} {
		t.Run(order[0].event+" first", func(t *testing.T) {
			rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"https://gitlab.com/org/web.git","branch":"main","trigger_mode":"release"}`)
			var fetchCalls []fakeGitSourceFetchCall
			rt.gitSourceFetch = newFakeGitSourceFetch(&fetchCalls, t.TempDir(), new(bool), nil)
			fb := &fakeBuilder{tag: "web:v1"}
			rt.builder = fb
			for _, d := range order {
				rec := postGitWebhook(t, rt, "X-Gitlab-Token", created.WebhookSecret, d.body, map[string]string{"X-Gitlab-Event": d.event})
				if rec.Code >= http.StatusMultipleChoices {
					t.Fatalf("%s: status = %d, body = %s", d.event, rec.Code, rec.Body.String())
				}
			}
			if fb.calls != 1 || len(fetchCalls) != 1 || fetchCalls[0].sha != commit {
				t.Fatalf("builds = %d, fetches = %+v, want one build of %s", fb.calls, fetchCalls, commit)
			}
		})
	}
}

func TestGitHubRelease_TagPushAndReleaseDeployOnce(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const tagObject = "2222222222222222222222222222222222222222"
	release := []byte(`{"action":"published","release":{"tag_name":"v1.0.0"}}`)
	push := []byte(`{"ref":"refs/tags/v1.0.0","before":"` + zeroGitSHA + `","after":"` + tagObject + `","head_commit":{"id":"` + commit + `"}}`)
	type delivery struct {
		event string
		body  []byte
	}
	for _, order := range [][]delivery{
		{{"push", push}, {"release", release}},
		{{"release", release}, {"push", push}},
	} {
		t.Run(order[0].event+" first", func(t *testing.T) {
			stubTagCommit(t, commit, nil)
			rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"https://github.com/org/web.git","branch":"main","trigger_mode":"release"}`)
			var fetchCalls []fakeGitSourceFetchCall
			rt.gitSourceFetch = newFakeGitSourceFetch(&fetchCalls, t.TempDir(), new(bool), nil)
			fb := &fakeBuilder{tag: "web:v1"}
			rt.builder = fb
			for _, d := range order {
				rec := postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(created.WebhookSecret), d.body), d.body, map[string]string{"X-GitHub-Event": d.event})
				if rec.Code >= http.StatusMultipleChoices {
					t.Fatalf("%s: status = %d, body = %s", d.event, rec.Code, rec.Body.String())
				}
			}
			if fb.calls != 1 || len(fetchCalls) != 1 || fetchCalls[0].sha != commit {
				t.Fatalf("builds = %d, fetches = %+v, want one build of %s", fb.calls, fetchCalls, commit)
			}
			if order[0].event == "release" && fb.lastReq.CommitSHA != "v1.0.0" {
				t.Errorf("image label = %q, want the tag name", fb.lastReq.CommitSHA)
			}
		})
	}
}

func stubTagCommit(t *testing.T, sha string, err error) {
	t.Helper()
	prev := resolveTagSHA
	resolveTagSHA = func(context.Context, string, string, string) (string, error) { return sha, err }
	t.Cleanup(func() { resolveTagSHA = prev })
}

func TestForgeRelease_GiteaDraftAndBadSignatureDoNotDeploy(t *testing.T) {
	rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"https://gitea.example.com/org/web.git","branch":"main","trigger_mode":"release"}`)
	fb := &fakeBuilder{tag: "web:v1"}
	rt.builder = fb
	headers := map[string]string{"X-Gitea-Event-Type": "release", "X-GitHub-Event": "release"}

	draft := []byte(`{"action":"published","release":{"tag_name":"v1.0.0","draft":true}}`)
	requireStatusOK(t, postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(created.WebhookSecret), draft), draft, headers))

	published := []byte(`{"action":"published","release":{"tag_name":"v1.0.0"}}`)
	rec := postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte("wrong"), published), published, headers)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature: status = %d, want 401", rec.Code)
	}
	if fb.calls != 0 {
		t.Fatalf("builds = %d, want 0", fb.calls)
	}
}

func TestRelease_SignedCommitsRequiredRefusesReleaseEvents(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	cases := []struct {
		name, repo, body string
		headers          func(secret string, body []byte) (string, string, map[string]string)
	}{
		{
			"gitlab", "https://gitlab.com/org/web.git",
			`{"object_kind":"release","action":"create","tag":"v1.0.0","commit":{"id":"` + commit + `"}}`,
			func(secret string, _ []byte) (string, string, map[string]string) {
				return "X-Gitlab-Token", secret, map[string]string{"X-Gitlab-Event": "Release Hook"}
			},
		},
		{
			"github", "https://github.com/org/web.git",
			`{"action":"published","release":{"tag_name":"v1.0.0"}}`,
			func(secret string, body []byte) (string, string, map[string]string) {
				return "X-Hub-Signature-256", sign([]byte(secret), body), map[string]string{"X-GitHub-Event": "release"}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"`+tc.repo+`","branch":"main","trigger_mode":"release"}`)
			if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyWebhookRequireSignedCommits, json.RawMessage(`true`), "test"); err != nil {
				t.Fatal(err)
			}
			var fetchCalls []fakeGitSourceFetchCall
			rt.gitSourceFetch = newFakeGitSourceFetch(&fetchCalls, t.TempDir(), new(bool), nil)
			fb := &fakeBuilder{tag: "web:v1"}
			rt.builder = fb

			body := []byte(tc.body)
			sigHeader, sig, headers := tc.headers(created.WebhookSecret, body)
			rec := postGitWebhook(t, rt, sigHeader, sig, body, headers)
			requireStatusOK(t, rec)
			if fb.calls != 0 || len(fetchCalls) != 0 || !strings.Contains(rec.Body.String(), "signed commits are required") {
				t.Fatalf("builds = %d, fetches = %d, body = %s, want a signed commit refusal", fb.calls, len(fetchCalls), rec.Body.String())
			}
		})
	}
}

func TestForgeRelease_WaitForCIResolvesTheTagInTheGate(t *testing.T) {
	rt, _, fake, log := gateWebhookRigSafety(t)
	fake.set(`[{"name":"test","status":"success"}]`)
	var tries atomic.Int32
	stubReleaseTag(t, func() (string, error) {
		if tries.Add(1) == 1 {
			return "", errReleaseTagNotFound
		}
		return gateSHA, nil
	})
	header := http.Header{}
	header.Set("X-Gitea-Event-Type", "release")
	body := []byte(`{"action":"published","release":{"tag_name":"v1.0.0"}}`)

	status, msg := rt.processGitPushWebhookPayload(t.Context(), "web", releaseGateSource(), body, header)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d, message = %s, want 202 while the gate resolves the tag", status, msg)
	}
	waitGateBackground(t, rt)
	if !anyCheckout(log, 5*time.Second) {
		t.Fatal("nothing deployed")
	}
	if got := log.seen(); len(got) != 1 || got[0] != gateSHA {
		t.Fatalf("checkouts = %v, want only %s", got, gateSHA)
	}
}
