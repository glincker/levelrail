package azuredevops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// StatusState is a commit or pull request status state.
type StatusState string

// States Azure DevOps accepts.
const (
	StatusPending   StatusState = "pending"
	StatusSucceeded StatusState = "succeeded"
	StatusFailed    StatusState = "failed"
	StatusError     StatusState = "error"
)

const (
	// pullRequestPageSize is the API page size; the total is capped by ListOptions.
	pullRequestPageSize = 100
	defaultStatusGenre  = "levelrail"
	cloudHost           = "dev.azure.com"
	legacyCloudSuffix   = ".visualstudio.com"
	gitSegment          = "_git"
)

// Status is one build or deploy state. Context is "genre/name", as in
// "levelrail/deploy/shop".
type Status struct {
	State       StatusState
	TargetURL   string
	Description string
	Context     string
}

type statusBody struct {
	State       StatusState   `json:"state"`
	Description string        `json:"description,omitempty"`
	TargetURL   string        `json:"targetUrl,omitempty"`
	Context     statusContext `json:"context"`
	IterationID int           `json:"iterationId,omitempty"`
}

type statusContext struct {
	Name  string `json:"name"`
	Genre string `json:"genre"`
}

func (s Status) body(iteration int) (*bytes.Reader, error) {
	// ref: 9963bd7d3105
	genre, name, ok := strings.Cut(s.Context, "/")
	if !ok {
		genre, name = defaultStatusGenre, s.Context
	}
	raw, err := json.Marshal(statusBody{
		State: s.State, Description: s.Description, TargetURL: s.TargetURL,
		Context: statusContext{Name: name, Genre: genre}, IterationID: iteration,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: encode status: %w", errPrefix, err)
	}
	return bytes.NewReader(raw), nil
}

// CreateCommitStatus posts s on a commit of "PROJECT/repo". The token needs
// the Code (Status) scope.
func (c *Client) CreateCommitStatus(ctx context.Context, instanceURL, token, repo, sha string, s Status) error {
	path, err := repoPath(repo)
	if err != nil {
		return err
	}
	body, err := s.body(0)
	if err != nil {
		return err
	}
	u := apiURL(instanceURL, path+"/commits/"+url.PathEscape(sha)+"/statuses", nil)
	return c.do(ctx, http.MethodPost, u, token, body, nil)
}

// CreatePullRequestStatuses posts s on every active pull request whose source
// head is sha, since a commit status does not show on the pull request page.
func (c *Client) CreatePullRequestStatuses(ctx context.Context, instanceURL, token, repo, sha string, s Status, opts gitprovider.ListOptions) error {
	path, err := repoPath(repo)
	if err != nil {
		return err
	}
	ids, err := c.pullRequestsAt(ctx, instanceURL, token, path, sha, opts)
	if err != nil {
		return err
	}
	for _, id := range ids {
		pr := path + "/pullRequests/" + strconv.Itoa(id)
		iteration, err := c.iterationAt(ctx, instanceURL, token, pr, sha, opts.Retry)
		if err != nil {
			return err
		}
		body, err := s.body(iteration)
		if err != nil {
			return err
		}
		if err := c.do(ctx, http.MethodPost, apiURL(instanceURL, pr+"/statuses", nil), token, body, nil); err != nil {
			return err
		}
	}
	return nil
}

type commitRef struct {
	CommitID string `json:"commitId"`
}

func (c *Client) pullRequestsAt(ctx context.Context, instanceURL, token, path, sha string, opts gitprovider.ListOptions) ([]int, error) {
	var ids []int
	for seen := 0; !opts.Reached(seen); {
		var resp struct {
			Value []struct {
				ID   int       `json:"pullRequestId"`
				Head commitRef `json:"lastMergeSourceCommit"`
			} `json:"value"`
		}
		q := url.Values{
			"searchCriteria.status": {"active"},
			"$top":                  {strconv.Itoa(pullRequestPageSize)},
			"$skip":                 {strconv.Itoa(seen)},
		}
		u := apiURL(instanceURL, path+"/pullrequests", q)
		err := gitprovider.WithRetry(ctx, opts.Retry, apiName, func() error {
			resp.Value = nil
			return c.do(ctx, http.MethodGet, u, token, nil, &resp)
		})
		if err != nil {
			return nil, err
		}
		for _, pr := range resp.Value {
			if strings.EqualFold(pr.Head.CommitID, sha) {
				ids = append(ids, pr.ID)
			}
		}
		if len(resp.Value) < pullRequestPageSize {
			break
		}
		seen += len(resp.Value)
	}
	return ids, nil
}

// iterationAt pins the status to the push it describes, so a later push does
// not inherit it. Zero when no iteration has sha as its source head.
func (c *Client) iterationAt(ctx context.Context, instanceURL, token, pr, sha string, retry gitprovider.RetryPolicy) (int, error) {
	var resp struct {
		Value []struct {
			ID   int       `json:"id"`
			Head commitRef `json:"sourceRefCommit"`
		} `json:"value"`
	}
	u := apiURL(instanceURL, pr+"/iterations", nil)
	err := gitprovider.WithRetry(ctx, retry, apiName, func() error {
		resp.Value = nil
		return c.do(ctx, http.MethodGet, u, token, nil, &resp)
	})
	if err != nil {
		return 0, err
	}
	for _, it := range slices.Backward(resp.Value) {
		if strings.EqualFold(it.Head.CommitID, sha) {
			return it.ID, nil
		}
	}
	return 0, nil
}

// RepoFor returns "PROJECT/repo" when a repository (lowercase host, URL path
// with its _git segment) belongs to the organization at instanceURL. Services
// organizations share one host, so the organization itself must match.
func RepoFor(instanceURL, host, path string) (string, bool) {
	u, err := url.Parse(instanceURL)
	if err != nil || host == "" {
		return "", false
	}
	want := strings.ToLower(u.Hostname())
	prefix := splitPath(u.Path)
	segs := splitPath(path)
	if org, ok := cloudOrg(want, prefix); ok {
		got, ok := cloudOrg(host, segs)
		if !ok || !strings.EqualFold(org, got) {
			return "", false
		}
		if host == cloudHost {
			segs = segs[1:]
		} else if len(segs) > 0 && strings.EqualFold(segs[0], "DefaultCollection") {
			segs = segs[1:]
		}
	} else {
		if host != want || len(segs) < len(prefix) || !slices.EqualFunc(prefix, segs[:len(prefix)], strings.EqualFold) {
			return "", false
		}
		segs = segs[len(prefix):]
	}
	switch {
	case len(segs) == 3 && segs[1] == gitSegment:
		return segs[0] + "/" + segs[2], true
	// The short form leaves the project out when it is named like its repository.
	case len(segs) == 2 && segs[0] == gitSegment:
		return segs[1] + "/" + segs[1], true
	}
	return "", false
}

func splitPath(p string) []string {
	if p = strings.Trim(p, "/"); p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// cloudOrg names the Azure DevOps Services organization of a host and path.
func cloudOrg(host string, segs []string) (string, bool) {
	if host == cloudHost {
		if len(segs) == 0 {
			return "", false
		}
		return segs[0], true
	}
	if org, ok := strings.CutSuffix(host, legacyCloudSuffix); ok {
		return org, true
	}
	return "", false
}
