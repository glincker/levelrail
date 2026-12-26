package webhook

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

func headerWith(key, value string) http.Header {
	h := http.Header{}
	h.Set(key, value)
	return h
}

func TestIsPullRequestEvent(t *testing.T) {
	tests := []struct {
		name   string
		header http.Header
		want   bool
	}{
		{"github pull_request", headerWith("X-GitHub-Event", "pull_request"), true},
		{"github push", headerWith("X-GitHub-Event", "push"), false},
		{"gitlab merge request", headerWith("X-Gitlab-Event", "Merge Request Hook"), true},
		{"gitlab push", headerWith("X-Gitlab-Event", "Push Hook"), false},
		{"bitbucket created", headerWith("X-Event-Key", "pullrequest:created"), true},
		{"bitbucket push", headerWith("X-Event-Key", "repo:push"), false},
		{"gitea pull_request", headerWith("X-Gitea-Event-Type", "pull_request"), true},
		{"gitea push", headerWith("X-Gitea-Event-Type", "push"), false},
		{"no headers", http.Header{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsPullRequestEvent(tt.header); got != tt.want {
				t.Errorf("IsPullRequestEvent() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParsePullRequestEventForProvider_GitHub(t *testing.T) {
	body := []byte(`{
		"action": "opened",
		"number": 42,
		"pull_request": {"head": {"ref": "feature-x", "sha": "abc123"}, "base": {"ref": "main"}}
	}`)
	got, err := ParsePullRequestEventForProvider(body, headerWith("X-GitHub-Event", "pull_request"))
	if err != nil {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
	}
	want := PullRequestEvent{Action: PullRequestOpened, Number: 42, HeadRef: "feature-x", HeadSHA: "abc123", BaseRef: "main", LabelsKnown: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
	}
}

func TestParsePullRequestEventForProvider_GitHubSynchronizeAndClosed(t *testing.T) {
	tests := []struct {
		action string
		want   PullRequestAction
	}{
		{"synchronize", PullRequestSynchronize},
		{"reopened", PullRequestOpened},
		{"closed", PullRequestClosed},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			body := []byte(`{"action":"` + tt.action + `","number":7,"pull_request":{"head":{"ref":"x","sha":"sha1"},"base":{"ref":"main"}}}`)
			got, err := ParsePullRequestEventForProvider(body, headerWith("X-GitHub-Event", "pull_request"))
			if err != nil {
				t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
			}
			if got.Action != tt.want {
				t.Errorf("action = %q, want %q", got.Action, tt.want)
			}
		})
	}
}

func TestParsePullRequestEventForProvider_GitHubUnrecognizedAction(t *testing.T) {
	body := []byte(`{"action":"assigned","number":7,"pull_request":{"head":{"ref":"x","sha":"sha1"}}}`)
	_, err := ParsePullRequestEventForProvider(body, headerWith("X-GitHub-Event", "pull_request"))
	if !errors.Is(err, ErrPullRequestEventFieldsMissing) {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v, want ErrPullRequestEventFieldsMissing", err)
	}
}

// gitlabMergeRequestFixture builds a Merge Request Hook payload shaped
// like GitLab's own documented example
// (https://docs.gitlab.com/user/project/integrations/webhook_events/#merge-request-events),
// trimmed to the fields object_attributes carries in every real
// delivery this package reads plus a representative sample of the
// surrounding fields (user, project, labels, changes) a real payload
// always includes, to make sure the parser tolerates unknown sibling
// fields rather than depending on the payload being pre-trimmed.
func gitlabMergeRequestFixture(action string, iid int, sourceBranch, targetBranch, commitID string) []byte {
	return []byte(fmt.Sprintf(`{
		"object_kind": "merge_request",
		"user": {"name": "Ada Lovelace", "username": "ada"},
		"project": {"id": 123, "name": "widgets", "default_branch": "main"},
		"object_attributes": {
			"id": 555, "iid": %d, "title": "Add widget support",
			"action": %q, "source_branch": %q,
			"target_branch": %q, "state": "opened",
			"merge_status": "unchecked",
			"last_commit": {"id": %q, "message": "add widget", "author": {"name": "Ada Lovelace"}}
		},
		"labels": [],
		"changes": {}
	}`, iid, action, sourceBranch, targetBranch, commitID))
}

// TestParsePullRequestEventForProvider_GitLab covers the "open" action:
// GitLab's Merge Request Hook fires this the moment an MR is created,
// the merge-request equivalent of GitHub's "opened".
func TestParsePullRequestEventForProvider_GitLab(t *testing.T) {
	body := gitlabMergeRequestFixture("open", 9, "feature-y", "main", "def456")
	got, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitlab-Event", "Merge Request Hook"))
	if err != nil {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
	}
	want := PullRequestEvent{Action: PullRequestOpened, Number: 9, HeadRef: "feature-y", HeadSHA: "def456", BaseRef: "main", LabelsKnown: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
	}
}

// TestParsePullRequestEventForProvider_GitLabSynchronizeReopenAndClosed
// covers the remaining action values GitLab's own docs list for
// object_attributes.action: "update" (new commits pushed to an
// already-open MR, this package's synchronize equivalent), "reopen",
// "close" (closed without merging), and "merge" (closed via merge).
// Each case asserts Number/HeadRef/HeadSHA/BaseRef, not just Action, so
// a field-path regression in gitlabPullRequestPayload would fail here
// even if the wrong action still happened to normalize correctly.
func TestParsePullRequestEventForProvider_GitLabSynchronizeReopenAndClosed(t *testing.T) {
	tests := []struct {
		action string
		want   PullRequestAction
	}{
		{"update", PullRequestSynchronize},
		{"reopen", PullRequestOpened},
		{"close", PullRequestClosed},
		{"merge", PullRequestClosed},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			body := gitlabMergeRequestFixture(tt.action, 14, "fix-bug", "develop", "abc999")
			got, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitlab-Event", "Merge Request Hook"))
			if err != nil {
				t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
			}
			want := PullRequestEvent{Action: tt.want, Number: 14, HeadRef: "fix-bug", HeadSHA: "abc999", BaseRef: "develop", LabelsKnown: true, Reopened: tt.action == "reopen"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
			}
		})
	}
}

// Approval deliveries are not lifecycle events but must be told apart from malformed ones.
func TestParsePullRequestEventForProvider_GitLabApprovalActionIgnored(t *testing.T) {
	for _, action := range []string{"approval", "approved", "unapproval", "unapproved"} {
		body := gitlabMergeRequestFixture(action, 14, "fix-bug", "develop", "abc999")
		_, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitlab-Event", "Merge Request Hook"))
		if !errors.Is(err, ErrPullRequestActionIgnored) || !errors.Is(err, ErrPullRequestEventFieldsMissing) {
			t.Fatalf("%s: error = %v, want ErrPullRequestActionIgnored", action, err)
		}
	}
	body := gitlabMergeRequestFixture("bogus", 14, "fix-bug", "develop", "abc999")
	if _, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitlab-Event", "Merge Request Hook")); errors.Is(err, ErrPullRequestActionIgnored) {
		t.Fatalf("unknown action must stay an error, got %v", err)
	}
}

// bitbucketPullRequestFixture builds a pullrequest:* payload shaped
// like Bitbucket Cloud's own documented examples
// (https://support.atlassian.com/bitbucket-cloud/docs/event-payloads/#Pull-request-created,
// same page's Updated/Fulfilled/Rejected sections), including the
// surrounding actor/repository fields a real delivery always carries
// alongside the pullrequest object this package actually reads.
func bitbucketPullRequestFixture(id int, sourceBranch, sourceHash, destBranch string) []byte {
	return []byte(fmt.Sprintf(`{
		"actor": {"username": "ada", "display_name": "Ada Lovelace"},
		"repository": {"full_name": "acme/widgets", "name": "widgets"},
		"pullrequest": {
			"id": %d,
			"title": "Add widget support",
			"state": "OPEN",
			"source": {
				"branch": {"name": %q},
				"commit": {"hash": %q}
			},
			"destination": {
				"branch": {"name": %q},
				"commit": {"hash": "0000000000000000000000000000000000000000"}
			}
		}
	}`, id, sourceBranch, sourceHash, destBranch))
}

// TestParsePullRequestEventForProvider_Bitbucket covers
// pullrequest:created, the event Bitbucket Cloud fires when a pull
// request is opened.
func TestParsePullRequestEventForProvider_Bitbucket(t *testing.T) {
	body := bitbucketPullRequestFixture(3, "feature-z", "ghi789", "main")
	got, err := ParsePullRequestEventForProvider(body, headerWith("X-Event-Key", "pullrequest:created"))
	if err != nil {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
	}
	want := PullRequestEvent{Action: PullRequestOpened, Number: 3, HeadRef: "feature-z", HeadSHA: "ghi789", BaseRef: "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
	}
}

// TestParsePullRequestEventForProvider_BitbucketUpdatedFulfilledAndRejected
// covers pullrequest:updated (this package's synchronize equivalent,
// fired on new commits and on metadata changes alike), pullrequest:fulfilled
// (merged), and pullrequest:rejected (declined), each asserting the
// full parsed event, not just Action, against a distinct fixture.
func TestParsePullRequestEventForProvider_BitbucketUpdatedFulfilledAndRejected(t *testing.T) {
	tests := []struct {
		eventKey string
		want     PullRequestAction
	}{
		{"pullrequest:updated", PullRequestSynchronize},
		{"pullrequest:fulfilled", PullRequestClosed},
		{"pullrequest:rejected", PullRequestClosed},
	}
	for _, tt := range tests {
		t.Run(tt.eventKey, func(t *testing.T) {
			body := bitbucketPullRequestFixture(8, "hotfix-y", "jkl012", "release")
			got, err := ParsePullRequestEventForProvider(body, headerWith("X-Event-Key", tt.eventKey))
			if err != nil {
				t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
			}
			want := PullRequestEvent{Action: tt.want, Number: 8, HeadRef: "hotfix-y", HeadSHA: "jkl012", BaseRef: "release"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
			}
		})
	}
}

// giteaPullRequestFixture builds a pull_request event payload shaped
// like Gitea's own structs.PullRequestPayload
// (modules/structs/hook.go): a top-level "action"/"number" plus a
// nested "pull_request" object carrying head/base branch info, the
// same GitHub-shaped nesting githubPullRequestPayload uses, including a
// representative sample of the surrounding fields (repository, sender)
// a real delivery always includes.
func giteaPullRequestFixture(action string, number int, headRef, headSHA, baseRef string) []byte {
	return []byte(fmt.Sprintf(`{
		"action": %q,
		"number": %d,
		"pull_request": {
			"number": %d,
			"head": {"label": %q, "ref": %q, "sha": %q},
			"base": {"label": %q, "ref": %q}
		},
		"repository": {"full_name": "acme/widgets"},
		"sender": {"login": "ada"}
	}`, action, number, number, headRef, headRef, headSHA, baseRef, baseRef))
}

// TestParsePullRequestEventForProvider_Gitea covers "opened", the
// action Gitea fires when a pull request is created.
func TestParsePullRequestEventForProvider_Gitea(t *testing.T) {
	body := giteaPullRequestFixture("opened", 5, "feature-w", "mno345", "main")
	got, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitea-Event-Type", "pull_request"))
	if err != nil {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
	}
	want := PullRequestEvent{Action: PullRequestOpened, Number: 5, HeadRef: "feature-w", HeadSHA: "mno345", BaseRef: "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
	}
}

func TestParsePullRequestLabels(t *testing.T) {
	gh := []byte(`{"action":"labeled","number":3,"label":{"name":"preview"},"pull_request":{"head":{"ref":"f","sha":"abc"},"base":{"ref":"main"},"labels":[{"name":"preview"},{"name":"bug"}]}}`)
	ev, err := ParsePullRequestEventForProvider(gh, headerWith("X-GitHub-Event", "pull_request"))
	if err != nil || !ev.LabelsKnown || ev.LabelAdded != "preview" || !ev.HasLabel("BUG") {
		t.Fatalf("github labels = %+v, err %v", ev, err)
	}
	gl := []byte(`{"object_attributes":{"iid":4,"action":"update","last_commit":{"id":"abc"}},"labels":[{"title":"preview"}]}`)
	ev, err = ParsePullRequestEventForProvider(gl, headerWith("X-Gitlab-Event", "Merge Request Hook"))
	if err != nil || !ev.LabelsKnown || !ev.HasLabel("preview") || ev.LabelAdded != "" {
		t.Fatalf("gitlab labels = %+v, err %v", ev, err)
	}
}

// TestParsePullRequestEventForProvider_GiteaSynchronizedReopenAndClosed
// covers Gitea's own HookIssueAction values relevant to a pull request's
// lifecycle: "synchronized" (new commits pushed, spelled differently
// from GitHub's "synchronize" but normalized to the same
// PullRequestSynchronize), "reopened", and "closed".
func TestParsePullRequestEventForProvider_GiteaSynchronizedReopenAndClosed(t *testing.T) {
	tests := []struct {
		action string
		want   PullRequestAction
	}{
		{"synchronized", PullRequestSynchronize},
		{"reopened", PullRequestOpened},
		{"closed", PullRequestClosed},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			body := giteaPullRequestFixture(tt.action, 11, "fix-w", "pqr678", "develop")
			got, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitea-Event-Type", "pull_request"))
			if err != nil {
				t.Fatalf("ParsePullRequestEventForProvider() error = %v", err)
			}
			want := PullRequestEvent{Action: tt.want, Number: 11, HeadRef: "fix-w", HeadSHA: "pqr678", BaseRef: "develop", Reopened: tt.action == "reopened"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ParsePullRequestEventForProvider() = %+v, want %+v", got, want)
			}
		})
	}
}

// TestParsePullRequestEventForProvider_GiteaReviewActionIgnored
// documents current, deliberate behavior for an action value Gitea's
// pull_request event can send that this package has no use for
// ("review_requested", fired when a reviewer is requested, not a code
// change): normalizePullRequestAction has no case for it, the same
// "not a lifecycle event this package acts on" outcome
// TestParsePullRequestEventForProvider_GitLabApprovalActionIgnored
// documents for GitLab's own approval events.
func TestParsePullRequestEventForProvider_GiteaReviewActionIgnored(t *testing.T) {
	body := giteaPullRequestFixture("review_requested", 11, "fix-w", "pqr678", "develop")
	_, err := ParsePullRequestEventForProvider(body, headerWith("X-Gitea-Event-Type", "pull_request"))
	if !errors.Is(err, ErrPullRequestEventFieldsMissing) {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v, want ErrPullRequestEventFieldsMissing", err)
	}
}

func TestParsePullRequestEventForProvider_MalformedJSON(t *testing.T) {
	_, err := ParsePullRequestEventForProvider([]byte("not json"), headerWith("X-GitHub-Event", "pull_request"))
	if err == nil {
		t.Fatal("ParsePullRequestEventForProvider() error = nil, want an error for malformed JSON")
	}
}

func TestParsePullRequestEventForProvider_MissingSHA(t *testing.T) {
	body := []byte(`{"action":"opened","number":1,"pull_request":{"head":{"ref":"x","sha":""}}}`)
	_, err := ParsePullRequestEventForProvider(body, headerWith("X-GitHub-Event", "pull_request"))
	if !errors.Is(err, ErrPullRequestEventFieldsMissing) {
		t.Fatalf("ParsePullRequestEventForProvider() error = %v, want ErrPullRequestEventFieldsMissing", err)
	}
}

func TestParsePullRequestEventForProvider_HarmlessActionsIgnored(t *testing.T) {
	for _, header := range []string{"X-GitHub-Event", "X-Gitea-Event-Type"} {
		for _, action := range []string{
			"converted_to_draft", "auto_merge_enabled", "auto_merge_disabled", "milestoned", "demilestoned",
			"locked", "unlocked", "enqueued", "dequeued", "label_updated", "label_cleared",
		} {
			body := []byte(`{"action":"` + action + `"}`)
			_, err := ParsePullRequestEventForProvider(body, headerWith(header, "pull_request"))
			if !errors.Is(err, ErrPullRequestActionIgnored) {
				t.Errorf("%s %s: error = %v, want ErrPullRequestActionIgnored", header, action, err)
			}
		}
		_, err := ParsePullRequestEventForProvider([]byte(`{"action":"mystery"}`), headerWith(header, "pull_request"))
		if err == nil || errors.Is(err, ErrPullRequestActionIgnored) {
			t.Errorf("%s unknown shape: error = %v, want a missing fields error", header, err)
		}
	}
}
