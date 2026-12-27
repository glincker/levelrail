package bitbucketserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// webhookName marks the hooks this control plane owns so DeleteRepoWebhook never touches a hook someone else added.
const webhookName = "levelrail"

type webhookRequest struct {
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Active        bool              `json:"active"`
	Events        []string          `json:"events"`
	Configuration map[string]string `json:"configuration"`
}

// CreateRepoWebhook registers a push and pull request comment webhook on "PROJECT/slug".
// The secret makes Bitbucket sign each delivery with X-Hub-Signature (sha256=).
func (c *Client) CreateRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL, secret string) error {
	base, err := repoPath(instanceURL, repo)
	if err != nil {
		return err
	}
	body, err := json.Marshal(webhookRequest{ //nolint:gosec // secret configures delivery signing on the provider, it is not leaked
		Name: webhookName, URL: hookURL, Active: true,
		Events:        []string{"repo:refs_changed", "pr:comment:added"},
		Configuration: map[string]string{"secret": secret},
	})
	if err != nil {
		return fmt.Errorf("%s: marshal webhook request: %w", errPrefix, err)
	}
	return c.do(ctx, http.MethodPost, base+"/webhooks", token, bytes.NewReader(body), nil)
}

type repoWebhook struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// webhooksAt lists the repository's webhooks pointing at hookURL, whoever added them.
func (c *Client) webhooksAt(ctx context.Context, base, token, hookURL string) ([]repoWebhook, error) {
	var out []repoWebhook
	for start := 0; ; {
		var resp page[repoWebhook]
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s/webhooks?limit=%d&start=%d", base, pageLimit, start), token, nil, &resp); err != nil {
			return nil, err
		}
		for _, h := range resp.Values {
			if h.URL == hookURL {
				out = append(out, h)
			}
		}
		if resp.IsLastPage || resp.NextPageStart <= start {
			return out, nil
		}
		start = resp.NextPageStart
	}
}

// HasRepoWebhook reports whether any webhook already points at hookURL.
func (c *Client) HasRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL string) (bool, error) {
	base, err := repoPath(instanceURL, repo)
	if err != nil {
		return false, err
	}
	hooks, err := c.webhooksAt(ctx, base, token, hookURL)
	return len(hooks) > 0, err
}

// DeleteRepoWebhook removes this control plane's webhook pointing at hookURL; it is a no-op when none exists.
func (c *Client) DeleteRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL string) error {
	base, err := repoPath(instanceURL, repo)
	if err != nil {
		return err
	}
	hooks, err := c.webhooksAt(ctx, base, token, hookURL)
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if h.Name == webhookName {
			return c.do(ctx, http.MethodDelete, base+"/webhooks/"+strconv.Itoa(h.ID), token, nil, nil)
		}
	}
	return nil
}
