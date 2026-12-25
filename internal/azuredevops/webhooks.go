package azuredevops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
)

const (
	pushEventType = "git.push"
	hookPublisher = "tfs"
	// hookRollbackTimeout bounds the cleanup that outlives a cancelled request.
	hookRollbackTimeout = 30 * time.Second
)

// hookEventTypes are the service hook events a repository webhook covers.
var hookEventTypes = []string{pushEventType, pullRequestCreatedType, pullRequestUpdatedType}

// repoHooks are the subscriptions one webhook needs. Updates are narrowed to
// pushes and status changes, so a vote or a reviewer change starts nothing.
var repoHooks = []struct{ event, notification string }{
	{pushEventType, ""},
	{pullRequestCreatedType, ""},
	{pullRequestUpdatedType, "PushNotification"},
	{pullRequestUpdatedType, "StatusUpdateNotification"},
}

type subscription struct {
	ID             string            `json:"id,omitempty"`
	PublisherID    string            `json:"publisherId"`
	EventType      string            `json:"eventType"`
	ResourceVer    string            `json:"resourceVersion"`
	ConsumerID     string            `json:"consumerId"`
	ConsumerAction string            `json:"consumerActionId"`
	PublisherIn    map[string]string `json:"publisherInputs"`
	ConsumerIn     map[string]string `json:"consumerInputs"`
}

// CreateRepoWebhook subscribes the push and pull request service hooks of one
// repository, replacing the ones already pointing at hookURL so no event is
// delivered twice. Service hooks cannot HMAC-sign, so the secret rides as the
// basic-auth password.
func (c *Client) CreateRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL, secret string) error {
	r, err := c.GetRepo(ctx, instanceURL, token, repo)
	if err != nil {
		return err
	}
	old, err := c.subscriptionsAt(ctx, instanceURL, token, r, hookURL)
	if err != nil {
		return err
	}
	var created []subscription
	for _, h := range repoHooks {
		in := map[string]string{"projectId": r.ProjectID, "repository": r.ID}
		if h.notification != "" {
			in["notificationType"] = h.notification
		}
		sub, err := c.createSubscription(ctx, instanceURL, token, subscription{
			PublisherID: hookPublisher, EventType: h.event, ResourceVer: "1.0",
			ConsumerID: "webHooks", ConsumerAction: "httpRequest", PublisherIn: in,
			ConsumerIn: map[string]string{"url": hookURL, "basicAuthUsername": WebhookUser, "basicAuthPassword": secret},
		})
		if err != nil {
			// Half a webhook looks registered but misses events, so take back what was made.
			undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), hookRollbackTimeout)
			defer cancel()
			return errors.Join(err, c.deleteSubscriptions(undo, instanceURL, token, r, created))
		}
		created = append(created, sub)
	}
	return c.deleteSubscriptions(ctx, instanceURL, token, r, old)
}

func (c *Client) createSubscription(ctx context.Context, instanceURL, token string, s subscription) (subscription, error) {
	body, err := json.Marshal(s) //nolint:gosec // secret authenticates deliveries on the provider side, it is not leaked
	if err != nil {
		return subscription{}, fmt.Errorf("%s: marshal webhook request: %w", errPrefix, err)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, apiURL(instanceURL, "/_apis/hooks/subscriptions", nil), token, bytes.NewReader(body), &out); err != nil {
		return subscription{}, err
	}
	s.ID = out.ID
	return s, nil
}

// deleteSubscriptions removes subs that name r. A project wide one was not made here and stays.
func (c *Client) deleteSubscriptions(ctx context.Context, instanceURL, token string, r Repo, subs []subscription) error {
	var errs []error
	for _, s := range subs {
		if s.ID == "" || s.PublisherIn["repository"] != r.ID {
			continue
		}
		u := apiURL(instanceURL, "/_apis/hooks/subscriptions/"+url.PathEscape(s.ID), nil)
		if err := c.do(ctx, http.MethodDelete, u, token, nil, nil); err != nil && !gitprovider.IsNotFound(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// subscriptionsAt lists the push and pull request subscriptions pointing at
// hookURL that cover r. One without a repository covers the whole project.
func (c *Client) subscriptionsAt(ctx context.Context, instanceURL, token string, r Repo, hookURL string) ([]subscription, error) {
	var resp struct {
		Value []subscription `json:"value"`
	}
	q := url.Values{"publisherId": {hookPublisher}}
	if err := c.do(ctx, http.MethodGet, apiURL(instanceURL, "/_apis/hooks/subscriptions", q), token, nil, &resp); err != nil {
		return nil, err
	}
	var out []subscription
	for _, s := range resp.Value {
		repoID := s.PublisherIn["repository"]
		if slices.Contains(hookEventTypes, s.EventType) && s.ConsumerIn["url"] == hookURL && (repoID == r.ID || repoID == "" && s.PublisherIn["projectId"] == r.ProjectID) {
			out = append(out, s)
		}
	}
	return out, nil
}

// HasRepoWebhook reports whether every subscription in repoHooks covers repo and points at hookURL.
func (c *Client) HasRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL string) (bool, error) {
	r, err := c.GetRepo(ctx, instanceURL, token, repo)
	if err != nil {
		return false, err
	}
	subs, err := c.subscriptionsAt(ctx, instanceURL, token, r, hookURL)
	if err != nil {
		return false, err
	}
	for _, h := range repoHooks {
		if !slices.ContainsFunc(subs, func(s subscription) bool {
			return s.EventType == h.event && s.PublisherIn["notificationType"] == h.notification
		}) {
			return false, nil
		}
	}
	return true, nil
}

// DeleteRepoWebhook removes the subscriptions pointing at hookURL; it is a no-op when none exists.
func (c *Client) DeleteRepoWebhook(ctx context.Context, instanceURL, token, repo, hookURL string) error {
	r, err := c.GetRepo(ctx, instanceURL, token, repo)
	if err != nil {
		return err
	}
	subs, err := c.subscriptionsAt(ctx, instanceURL, token, r, hookURL)
	if err != nil {
		return err
	}
	return c.deleteSubscriptions(ctx, instanceURL, token, r, subs)
}
