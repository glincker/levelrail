package azuredevops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	pullRequestCreatedType = "git.pullrequest.created"
	pullRequestUpdatedType = "git.pullrequest.updated"

	pullRequestActive    = "active"
	pullRequestCompleted = "completed"
	pullRequestAbandoned = "abandoned"
)

// PullRequest is one pull request, reduced to what a preview needs.
type PullRequest struct {
	ID    int
	Draft bool
	// Status is active, completed or abandoned.
	Status  string
	HeadRef string
	HeadSHA string
	BaseRef string
	// Repo and HeadRepo are "PROJECT/repo". HeadRepo is empty when the source is unknown.
	Repo     string
	HeadRepo string
}

type repoRef struct {
	Name    string `json:"name"`
	Project struct {
		Name string `json:"name"`
	} `json:"project"`
}

func (r repoRef) fullName() string {
	// ref: b438302789f1
	if r.Name == "" || r.Project.Name == "" {
		return ""
	}
	return r.Project.Name + "/" + r.Name
}

type pullRequestResource struct {
	ID         int       `json:"pullRequestId"`
	Status     string    `json:"status"`
	Draft      bool      `json:"isDraft"`
	SourceRef  string    `json:"sourceRefName"`
	TargetRef  string    `json:"targetRefName"`
	Head       commitRef `json:"lastMergeSourceCommit"`
	Repository repoRef   `json:"repository"`
	ForkSource *struct {
		Repository repoRef `json:"repository"`
	} `json:"forkSource"`
}

func (p pullRequestResource) toPullRequest() PullRequest {
	pr := PullRequest{
		ID: p.ID, Draft: p.Draft, Status: p.Status, HeadSHA: p.Head.CommitID,
		HeadRef: strings.TrimPrefix(p.SourceRef, "refs/heads/"), BaseRef: strings.TrimPrefix(p.TargetRef, "refs/heads/"),
		Repo: p.Repository.fullName(),
	}
	pr.HeadRepo = pr.Repo
	if p.ForkSource != nil {
		pr.HeadRepo = p.ForkSource.Repository.fullName()
	}
	return pr
}

// EventType names the service hook event in body, or "" for a delivery that is not one this package handles.
func EventType(body []byte) string {
	var p struct {
		EventType string `json:"eventType"`
	}
	if json.Unmarshal(body, &p) != nil || !slices.Contains(hookEventTypes, p.EventType) {
		return ""
	}
	return p.EventType
}

// IsPullRequestPayload reports whether body is a pull request service hook delivery.
func IsPullRequestPayload(body []byte) bool {
	t := EventType(body)
	return t == pullRequestCreatedType || t == pullRequestUpdatedType
}

// ParsePullRequestEvent decodes a pull request delivery. HeadRepoFullName stays
// empty, which reads as a fork: the delivery does not reliably name a fork
// source, so only GetPullRequest may vouch for the repository.
func ParsePullRequestEvent(body []byte) (webhook.PullRequestEvent, error) {
	var p struct {
		EventType string              `json:"eventType"`
		Resource  pullRequestResource `json:"resource"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return webhook.PullRequestEvent{}, fmt.Errorf("%s: malformed pull request payload: %w", errPrefix, err)
	}
	pr := p.Resource.toPullRequest()
	pr.HeadRepo = ""
	action := webhook.PullRequestSynchronize
	if p.EventType == pullRequestCreatedType {
		action = webhook.PullRequestOpened
	}
	if pr.Repo == "" {
		return webhook.PullRequestEvent{}, webhook.ErrPullRequestEventFieldsMissing
	}
	return pr.Event(action)
}

// Event turns pr into a webhook event. action applies while the pull request
// is active; a completed or abandoned one is always closed.
func (pr PullRequest) Event(action webhook.PullRequestAction) (webhook.PullRequestEvent, error) {
	switch pr.Status {
	case pullRequestActive:
		if pr.HeadSHA == "" {
			return webhook.PullRequestEvent{}, webhook.ErrPullRequestEventFieldsMissing
		}
	case pullRequestCompleted, pullRequestAbandoned:
		action = webhook.PullRequestClosed
	default:
		return webhook.PullRequestEvent{}, webhook.ErrPullRequestEventFieldsMissing
	}
	if pr.ID == 0 || pr.BaseRef == "" {
		return webhook.PullRequestEvent{}, webhook.ErrPullRequestEventFieldsMissing
	}
	return webhook.PullRequestEvent{
		Action: action, Number: pr.ID, HeadRef: pr.HeadRef, HeadSHA: pr.HeadSHA, BaseRef: pr.BaseRef,
		HeadRepoFullName: pr.HeadRepo, BaseRepoFullName: pr.Repo, Draft: pr.Draft,
	}, nil
}

func pullRequestPath(repo string, id int) (string, error) {
	path, err := repoPath(repo)
	if err != nil {
		return "", err
	}
	return path + "/pullRequests/" + strconv.Itoa(id), nil
}

// GetPullRequest reads one pull request of "PROJECT/repo".
func (c *Client) GetPullRequest(ctx context.Context, instanceURL, token, repo string, id int) (PullRequest, error) {
	path, err := pullRequestPath(repo, id)
	if err != nil {
		return PullRequest{}, err
	}
	var resp pullRequestResource
	if err := c.do(ctx, http.MethodGet, apiURL(instanceURL, path, nil), token, nil, &resp); err != nil {
		return PullRequest{}, err
	}
	return resp.toPullRequest(), nil
}

type threadComment struct {
	ID      int64  `json:"id,omitempty"`
	Parent  int64  `json:"parentCommentId"`
	Content string `json:"content"`
	Type    string `json:"commentType,omitempty"`
	Deleted bool   `json:"isDeleted,omitempty"`
}

type commentThread struct {
	ID       int64           `json:"id,omitempty"`
	Status   string          `json:"status,omitempty"`
	Deleted  bool            `json:"isDeleted,omitempty"`
	Comments []threadComment `json:"comments"`
}

func (t commentThread) first() (threadComment, bool) {
	if t.Deleted || len(t.Comments) == 0 || t.Comments[0].Deleted {
		return threadComment{}, false
	}
	return t.Comments[0], true
}

// ListPullRequestComments returns the opening comment of every thread. The ID is the thread's.
func (c *Client) ListPullRequestComments(ctx context.Context, instanceURL, token, repo string, id int) ([]gitprovider.Comment, error) {
	path, err := pullRequestPath(repo, id)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Value []commentThread `json:"value"`
	}
	if err := c.do(ctx, http.MethodGet, apiURL(instanceURL, path+"/threads", nil), token, nil, &resp); err != nil {
		return nil, err
	}
	var out []gitprovider.Comment
	for _, t := range resp.Value {
		if cm, ok := t.first(); ok {
			out = append(out, gitprovider.Comment{ID: t.ID, Body: cm.Content})
		}
	}
	return out, nil
}

// CreatePullRequestComment opens a thread and returns its ID. The thread starts
// closed, so it never blocks a policy that wants every comment resolved.
func (c *Client) CreatePullRequestComment(ctx context.Context, instanceURL, token, repo string, id int, body string) (int64, error) {
	path, err := pullRequestPath(repo, id)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(commentThread{Status: "closed", Comments: []threadComment{{Content: body, Type: "text"}}})
	if err != nil {
		return 0, fmt.Errorf("%s: encode comment: %w", errPrefix, err)
	}
	var out commentThread
	if err := c.do(ctx, http.MethodPost, apiURL(instanceURL, path+"/threads", nil), token, bytes.NewReader(raw), &out); err != nil {
		return 0, err
	}
	return out.ID, nil
}

// UpdatePullRequestComment replaces the opening comment of a thread. A deleted one is a not found error.
func (c *Client) UpdatePullRequestComment(ctx context.Context, instanceURL, token, repo string, id int, threadID int64, body string) error {
	path, err := pullRequestPath(repo, id)
	if err != nil {
		return err
	}
	path += "/threads/" + strconv.FormatInt(threadID, 10)
	var t commentThread
	if err := c.do(ctx, http.MethodGet, apiURL(instanceURL, path, nil), token, nil, &t); err != nil {
		return err
	}
	cm, ok := t.first()
	if !ok {
		return &gitprovider.APIError{Prefix: errPrefix, API: apiName, StatusCode: http.StatusNotFound, Body: "comment was deleted"}
	}
	raw, err := json.Marshal(map[string]string{"content": body})
	if err != nil {
		return fmt.Errorf("%s: encode comment: %w", errPrefix, err)
	}
	u := apiURL(instanceURL, path+"/comments/"+strconv.FormatInt(cm.ID, 10), nil)
	return c.do(ctx, http.MethodPatch, u, token, bytes.NewReader(raw), nil)
}
