package githubapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// defaultRunnerGroupID is GitHub's built in runner group for repository runners.
const defaultRunnerGroupID = 1

// JITRunner is a registered single use runner. Encoded is a credential.
type JITRunner struct {
	ID      int64
	Encoded string
}

// GenerateJITRunnerConfig registers a just in time runner on one repository.
// token needs the repository Administration write permission.
func (c *Client) GenerateJITRunnerConfig(ctx context.Context, instanceURL, token, owner, repo, name string, labels []string) (JITRunner, error) {
	// ref: 523530cf1891
	body, err := json.Marshal(map[string]any{"name": name, "runner_group_id": defaultRunnerGroupID, "labels": labels})
	if err != nil {
		return JITRunner{}, fmt.Errorf("%s: encode runner config request: %w", errPrefix, err)
	}
	var out struct {
		Runner struct {
			ID int64 `json:"id"`
		} `json:"runner"`
		Encoded string `json:"encoded_jit_config"`
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runners/generate-jitconfig", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodPost, path, bearerPrefix+token, body, &out); err != nil {
		return JITRunner{}, err
	}
	if out.Encoded == "" {
		return JITRunner{}, errors.New(errPrefix + ": empty runner config in response")
	}
	return JITRunner{ID: out.Runner.ID, Encoded: out.Encoded}, nil
}

// GetRunHeadRepo returns the owner/name a workflow run's code came from.
// token needs the repository Actions read permission.
func (c *Client) GetRunHeadRepo(ctx context.Context, instanceURL, token, owner, repo string, runID int64) (string, error) {
	var out struct {
		HeadRepository struct {
			FullName string `json:"full_name"`
		} `json:"head_repository"`
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runs/%d", url.PathEscape(owner), url.PathEscape(repo), runID)
	if err := c.do(ctx, c.APIBaseURL(instanceURL), http.MethodGet, path, bearerPrefix+token, &out); err != nil {
		return "", err
	}
	return out.HeadRepository.FullName, nil
}

// DeleteRunner removes a repository runner. A runner that is already gone is not an error.
func (c *Client) DeleteRunner(ctx context.Context, instanceURL, token, owner, repo string, id int64) error {
	path := fmt.Sprintf("/repos/%s/%s/actions/runners/%d", url.PathEscape(owner), url.PathEscape(repo), id)
	err := c.do(ctx, c.APIBaseURL(instanceURL), http.MethodDelete, path, bearerPrefix+token, nil)
	if gitprovider.IsNotFound(err) {
		return nil
	}
	return err
}
