package webhook

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// PullRequestAction is a normalized pull-request lifecycle event,
// collapsing each provider's own action vocabulary (GitHub's
// opened/reopened/synchronize/closed, GitLab's open/reopen/update/
// close/merge, Bitbucket's created/updated/fulfilled/rejected event
// keys) down to the three this package's callers actually branch on.
type PullRequestAction string

const (
	// PullRequestOpened covers a pull request being opened or reopened:
	// a fresh preview deploy target.
	PullRequestOpened PullRequestAction = "opened"
	// PullRequestSynchronize covers new commits pushed to an
	// already-open pull request: redeploy its existing preview.
	PullRequestSynchronize PullRequestAction = "synchronize"
	// PullRequestClosed covers a pull request being closed, whether
	// merged or not: tear its preview down either way.
	PullRequestClosed PullRequestAction = "closed"
)

// PullRequestEvent is the subset of a provider's pull/merge request
// webhook payload this package needs to drive a preview environment.
type PullRequestEvent struct {
	Action PullRequestAction
	Number int
	// HeadRef is the pull request's source branch name, not a full
	// "refs/heads/"-prefixed ref: unlike PushEvent.Ref, no provider's
	// pull request payload carries one, and a preview deploy only ever
	// needs the branch name to name/label the preview, not to match it
	// against a target ref.
	HeadRef string
	HeadSHA string
	// BaseRef is the pull request's target branch name, compared against
	// a connected git source's own Branch the same way PushEvent.Ref is
	// compared against Config.TargetRef: a pull request against any
	// other branch is ignored.
	BaseRef string
	// HeadRepoFullName and BaseRepoFullName are the "owner/name" of the
	// repositories the source and target branches live in. Empty when the
	// payload carries none (for example a deleted fork).
	HeadRepoFullName string
	BaseRepoFullName string
	// Reopened marks an Opened action that was a reopened pull request
	// rather than a new one.
	Reopened bool
	// Ended marks a pull request the provider reports as already closed or merged.
	Ended bool
	// UpdatedAt is when the provider last changed the pull request, zero if unknown.
	UpdatedAt time.Time
	// Draft marks a draft pull request or merge request. Gitea sends no draft flag, so it is never set there.
	Draft bool
	// LabelsKnown is set for providers whose payload lists labels (GitHub, GitLab); others are never label gated.
	LabelsKnown bool
	Labels      []string
	// LabelAdded is the label a GitHub "labeled" delivery just added; empty for every other action.
	LabelAdded string
}

// HasLabel reports whether the pull request carries label, ignoring case.
func (e PullRequestEvent) HasLabel(label string) bool {
	for _, l := range e.Labels {
		if strings.EqualFold(l, label) {
			return true
		}
	}
	return false
}

// IsFork reports whether the pull request comes from a different
// repository than it targets. It fails closed: an event that names no
// head or base repository is treated as a fork, since code from an
// unknown source must not be trusted with secrets.
func (e PullRequestEvent) IsFork() bool {
	if e.HeadRepoFullName == "" || e.BaseRepoFullName == "" {
		return true
	}
	return !strings.EqualFold(e.HeadRepoFullName, e.BaseRepoFullName)
}

// ErrPullRequestEventFieldsMissing is returned by a provider-specific
// parse function when the payload decodes as valid JSON but is missing
// a field this package needs, or names an action outside this package's
// normalized vocabulary (normalizePullRequestAction).
var ErrPullRequestEventFieldsMissing = errors.New("webhook: pull request payload missing required fields")

// ErrPullRequestActionIgnored marks a known action that changes no code or lifecycle state.
var ErrPullRequestActionIgnored = fmt.Errorf("%w: action needs no preview change", ErrPullRequestEventFieldsMissing)

// Answered 200 by the caller: GitLab disables a hook that keeps failing.
func isIgnoredPullRequestAction(raw string) bool {
	switch raw {
	case "approval", "approved", "unapproval", "unapproved",
		"edited", "assigned", "unassigned", "unlabeled", "review_requested", "review_request_removed",
		"converted_to_draft", "auto_merge_enabled", "auto_merge_disabled", "milestoned", "demilestoned",
		"locked", "unlocked", "enqueued", "dequeued", "label_updated", "label_cleared":
		return true
	}
	return false
}

// normalizePullRequestAction maps a provider's own raw action string
// (or, for Bitbucket, its own event-key value) onto PullRequestAction.
// One shared table for all three providers: their vocabularies don't
// overlap in a way that would make a shared table ambiguous, so this
// avoids three near-identical switch statements silently drifting apart.
func isReopenAction(raw string) bool { return raw == "reopened" || raw == "reopen" }

func normalizePullRequestAction(raw string) (PullRequestAction, bool) {
	switch raw {
	case "opened", "reopened", "open", "reopen", "ready_for_review", "labeled", "pullrequest:created":
		return PullRequestOpened, true
	case "synchronize", "synchronized", "update", "pullrequest:updated":
		return PullRequestSynchronize, true
	case "closed", "close", "merge", "pullrequest:fulfilled", "pullrequest:rejected":
		return PullRequestClosed, true
	default:
		return "", false
	}
}

// isEndedPullRequestState matches GitHub, Gitea and GitLab states; "locked" is GitLab mid-merge.
func isEndedPullRequestState(state string) bool {
	return state == "closed" || state == "merged" || state == "locked"
}

func pullRequestTime(s string) time.Time {
	t, _ := parseGitLabTime(s) // its layouts include RFC3339, which the other providers send
	return t
}

// IsPullRequestEvent reports whether header names a provider's own pull
// request / merge request event, so a caller can route to
// ParsePullRequestEventForProvider instead of ParsePushEventForProvider
// before looking at the body at all. GitHub, GitLab, and Gitea each send
// an unambiguous event-name header on every delivery (X-GitHub-Event,
// X-Gitlab-Event, X-Gitea-Event-Type); Bitbucket reuses X-Event-Key,
// already read for its own push detection (ParsePushEventForProvider),
// just with a "pullrequest:"-prefixed value instead of "repo:push".
func IsPullRequestEvent(header http.Header) bool {
	if header.Get(HeaderGitHubEvent) == "pull_request" {
		return true
	}
	if header.Get(HeaderGitLabEvent) == "Merge Request Hook" {
		return true
	}
	if header.Get(HeaderGiteaEventType) == "pull_request" {
		return true
	}
	key := header.Get(HeaderBitbucketEventKey)
	return strings.HasPrefix(key, "pullrequest:") && key != bitbucketCommentCreated
}

// ParsePullRequestEventForProvider dispatches to the right provider's
// own payload shape based on header, the same header-driven dispatch
// IsPullRequestEvent already uses to decide this function should even
// be called.
func ParsePullRequestEventForProvider(body []byte, header http.Header) (PullRequestEvent, error) {
	if header.Get(HeaderGitLabEvent) == "Merge Request Hook" {
		return parseGitLabPullRequestEvent(body)
	}
	if header.Get(HeaderGiteaEventType) == "pull_request" {
		return parseGiteaPullRequestEvent(body)
	}
	if eventKey := header.Get(HeaderBitbucketEventKey); strings.HasPrefix(eventKey, "pullrequest:") {
		return parseBitbucketPullRequestEvent(body, eventKey)
	}
	return parseGitHubPullRequestEvent(body)
}

// repoInfo is the repository object each provider except GitLab attaches to
// each side of a pull request; it is null when the source repository is gone.
type repoInfo struct {
	FullName string `json:"full_name"`
}

// githubPullRequestPayload is the subset of GitHub's pull_request event
// payload this package needs.
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
type githubPullRequestPayload struct {
	Action      string `json:"action"`
	Number      int    `json:"number"`
	PullRequest struct {
		Head struct {
			Ref  string   `json:"ref"`
			SHA  string   `json:"sha"`
			Repo repoInfo `json:"repo"`
		} `json:"head"`
		Base struct {
			Ref  string   `json:"ref"`
			Repo repoInfo `json:"repo"`
		} `json:"base"`
		State     string `json:"state"`
		UpdatedAt string `json:"updated_at"`
		Draft     bool   `json:"draft"`
		Labels    []struct {
			Name string `json:"name"`
		} `json:"labels"`
	} `json:"pull_request"`
	Label struct {
		Name string `json:"name"`
	} `json:"label"`
}

func parseGitHubPullRequestEvent(body []byte) (PullRequestEvent, error) {
	var p githubPullRequestPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return PullRequestEvent{}, fmt.Errorf("webhook: malformed github pull_request payload: %w", err)
	}
	if isIgnoredPullRequestAction(p.Action) {
		return PullRequestEvent{}, ErrPullRequestActionIgnored
	}
	action, ok := normalizePullRequestAction(p.Action)
	if !ok || p.Number == 0 || p.PullRequest.Head.SHA == "" {
		return PullRequestEvent{}, ErrPullRequestEventFieldsMissing
	}
	var labels []string
	for _, l := range p.PullRequest.Labels {
		labels = append(labels, l.Name)
	}
	added := ""
	if p.Action == "labeled" {
		added = p.Label.Name
	}
	return PullRequestEvent{
		Action: action, Number: p.Number,
		HeadRef: p.PullRequest.Head.Ref, HeadSHA: p.PullRequest.Head.SHA,
		BaseRef:          p.PullRequest.Base.Ref,
		HeadRepoFullName: p.PullRequest.Head.Repo.FullName,
		BaseRepoFullName: p.PullRequest.Base.Repo.FullName,
		Reopened:         isReopenAction(p.Action),
		Draft:            p.PullRequest.Draft,
		Ended:            isEndedPullRequestState(p.PullRequest.State),
		UpdatedAt:        pullRequestTime(p.PullRequest.UpdatedAt),
		LabelsKnown:      true,
		Labels:           labels,
		LabelAdded:       added,
	}, nil
}

// gitlabPullRequestPayload is the subset of GitLab's Merge Request Hook
// payload this package needs.
// https://docs.gitlab.com/user/project/integrations/webhook_events/#merge-request-events
type gitlabPullRequestPayload struct {
	ObjectAttributes struct {
		IID          int    `json:"iid"`
		Action       string `json:"action"`
		SourceBranch string `json:"source_branch"`
		TargetBranch string `json:"target_branch"`
		Source       struct {
			PathWithNamespace string `json:"path_with_namespace"`
		} `json:"source"`
		Target struct {
			PathWithNamespace string `json:"path_with_namespace"`
		} `json:"target"`
		LastCommit struct {
			ID string `json:"id"`
		} `json:"last_commit"`
		State     string `json:"state"`
		UpdatedAt string `json:"updated_at"`
		Draft     bool   `json:"draft"`
	} `json:"object_attributes"`
	Labels []struct {
		Title string `json:"title"`
	} `json:"labels"`
}

func parseGitLabPullRequestEvent(body []byte) (PullRequestEvent, error) {
	var p gitlabPullRequestPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return PullRequestEvent{}, fmt.Errorf("webhook: malformed gitlab merge request payload: %w", err)
	}
	if isIgnoredPullRequestAction(p.ObjectAttributes.Action) {
		return PullRequestEvent{}, ErrPullRequestActionIgnored
	}
	action, ok := normalizePullRequestAction(p.ObjectAttributes.Action)
	if !ok || p.ObjectAttributes.IID == 0 || p.ObjectAttributes.LastCommit.ID == "" {
		return PullRequestEvent{}, ErrPullRequestEventFieldsMissing
	}
	var labels []string
	for _, l := range p.Labels {
		labels = append(labels, l.Title)
	}
	return PullRequestEvent{
		Action: action, Number: p.ObjectAttributes.IID,
		HeadRef: p.ObjectAttributes.SourceBranch, HeadSHA: p.ObjectAttributes.LastCommit.ID,
		BaseRef:          p.ObjectAttributes.TargetBranch,
		HeadRepoFullName: p.ObjectAttributes.Source.PathWithNamespace,
		BaseRepoFullName: p.ObjectAttributes.Target.PathWithNamespace,
		Reopened:         isReopenAction(p.ObjectAttributes.Action),
		Draft:            p.ObjectAttributes.Draft,
		Ended:            isEndedPullRequestState(p.ObjectAttributes.State),
		UpdatedAt:        pullRequestTime(p.ObjectAttributes.UpdatedAt),
		LabelsKnown:      true,
		Labels:           labels,
	}, nil
}

// bitbucketPullRequestPayload is the subset of Bitbucket's pullrequest:*
// event payloads this package needs.
// https://support.atlassian.com/bitbucket-cloud/docs/event-payloads/#Pull-request-created
type bitbucketPullRequestPayload struct {
	PullRequest struct {
		ID        int    `json:"id"`
		Draft     bool   `json:"draft"`
		UpdatedOn string `json:"updated_on"`
		Source    struct {
			Branch struct {
				Name string `json:"name"`
			} `json:"branch"`
			Commit struct {
				Hash string `json:"hash"`
			} `json:"commit"`
			Repository repoInfo `json:"repository"`
		} `json:"source"`
		Destination struct {
			Branch struct {
				Name string `json:"name"`
			} `json:"branch"`
			Repository repoInfo `json:"repository"`
		} `json:"destination"`
	} `json:"pullrequest"`
}

func parseBitbucketPullRequestEvent(body []byte, eventKey string) (PullRequestEvent, error) {
	var p bitbucketPullRequestPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return PullRequestEvent{}, fmt.Errorf("webhook: malformed bitbucket pullrequest payload: %w", err)
	}
	action, ok := normalizePullRequestAction(eventKey)
	if !ok || p.PullRequest.ID == 0 || p.PullRequest.Source.Commit.Hash == "" {
		return PullRequestEvent{}, ErrPullRequestEventFieldsMissing
	}
	return PullRequestEvent{
		Action: action, Number: p.PullRequest.ID,
		HeadRef: p.PullRequest.Source.Branch.Name, HeadSHA: p.PullRequest.Source.Commit.Hash,
		BaseRef:          p.PullRequest.Destination.Branch.Name,
		HeadRepoFullName: p.PullRequest.Source.Repository.FullName,
		BaseRepoFullName: p.PullRequest.Destination.Repository.FullName,
		Draft:            p.PullRequest.Draft,
		UpdatedAt:        pullRequestTime(p.PullRequest.UpdatedOn),
	}, nil
}

// giteaPullRequestPayload is the subset of Gitea's pull_request event
// payload this package needs. Gitea's own structs.PullRequestPayload is
// GitHub-shaped (a top-level "number" plus a nested "pull_request"
// object), unlike GitLab's flatter object_attributes.
// https://gitea.com/gitea/go-sdk (modules/structs/hook.go, PullRequestPayload/PRBranchInfo)
type giteaPullRequestPayload struct {
	Action      string `json:"action"`
	Number      int    `json:"number"`
	PullRequest struct {
		Head struct {
			Ref  string   `json:"ref"`
			SHA  string   `json:"sha"`
			Repo repoInfo `json:"repo"`
		} `json:"head"`
		Base struct {
			Ref  string   `json:"ref"`
			Repo repoInfo `json:"repo"`
		} `json:"base"`
		State     string `json:"state"`
		UpdatedAt string `json:"updated_at"`
	} `json:"pull_request"`
}

func parseGiteaPullRequestEvent(body []byte) (PullRequestEvent, error) {
	var p giteaPullRequestPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return PullRequestEvent{}, fmt.Errorf("webhook: malformed gitea pull_request payload: %w", err)
	}
	if isIgnoredPullRequestAction(p.Action) {
		return PullRequestEvent{}, ErrPullRequestActionIgnored
	}
	action, ok := normalizePullRequestAction(p.Action)
	if !ok || p.Number == 0 || p.PullRequest.Head.SHA == "" {
		return PullRequestEvent{}, ErrPullRequestEventFieldsMissing
	}
	return PullRequestEvent{
		Action: action, Number: p.Number,
		HeadRef: p.PullRequest.Head.Ref, HeadSHA: p.PullRequest.Head.SHA,
		BaseRef:          p.PullRequest.Base.Ref,
		HeadRepoFullName: gitprovider.GiteaHeadRepo(p.PullRequest.Head.Ref, p.PullRequest.Head.Repo.FullName),
		BaseRepoFullName: p.PullRequest.Base.Repo.FullName,
		Reopened:         isReopenAction(p.Action),
		Ended:            isEndedPullRequestState(p.PullRequest.State),
		UpdatedAt:        pullRequestTime(p.PullRequest.UpdatedAt),
	}, nil
}
