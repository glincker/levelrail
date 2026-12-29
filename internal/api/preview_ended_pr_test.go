package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// GitLab sends "update" when a merged merge request is edited.
func TestPreviewNotRebuiltForEndedPullRequest(t *testing.T) {
	rt, secret, builder, _ := setUpPreviewAppWithGitLabNotifications(t, false)
	requireStatusOK(t, sendGitLabPullRequestWebhook(rt, secret, gitlabPullRequestBody("open")))
	requireStatusOK(t, sendGitLabPullRequestWebhook(rt, secret, gitlabPullRequestBody("merge")))
	built := len(builder.calls)

	var body map[string]any
	if err := json.Unmarshal(gitlabPullRequestBody("update"), &body); err != nil {
		t.Fatal(err)
	}
	attrs, ok := body["object_attributes"].(map[string]any)
	if !ok {
		t.Fatal("no object_attributes in the fixture")
	}
	attrs["state"] = "merged"
	edited, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	requireStatusOK(t, sendGitLabPullRequestWebhook(rt, secret, edited))

	if len(builder.calls) != built {
		t.Fatalf("builds = %d, want %d", len(builder.calls), built)
	}
	if _, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		t.Fatalf("preview lookup: error = %v, want not found", err)
	}
}

func TestPreviewIgnoresOlderUpdateDeliveredLate(t *testing.T) {
	rt, _, secret, builder := setUpPreviewApp(t)
	body := func(action, sha, updatedAt string) []byte {
		var m map[string]any
		if err := json.Unmarshal(githubPullRequestBody(action, 42, sha, "main"), &m); err != nil {
			t.Fatal(err)
		}
		pr, ok := m["pull_request"].(map[string]any)
		if !ok {
			t.Fatal("no pull_request in the fixture")
		}
		pr["updated_at"] = updatedAt
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, body("opened", "sha1", "2026-01-01T10:00:00Z")))
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, body("synchronize", "sha3", "2026-01-01T10:02:00Z")))
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, body("synchronize", "sha2", "2026-01-01T10:01:00Z")))

	p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42)
	if err != nil {
		t.Fatal(err)
	}
	if p.HeadSHA != "sha3" || len(builder.calls) != 2 {
		t.Fatalf("head = %q, builds = %d, want sha3 and 2", p.HeadSHA, len(builder.calls))
	}

	requireStatusOK(t, sendPullRequestWebhook(rt, secret, body("closed", "sha3", "2026-01-01T10:05:00Z")))
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, body("synchronize", "sha4", "2026-01-01T10:04:00Z")))
	if _, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		t.Fatalf("preview lookup after close: error = %v, want not found", err)
	}
	if len(builder.calls) != 2 {
		t.Fatalf("builds after close = %d, want 2", len(builder.calls))
	}
}
