// Package gitprovider holds the small slice of REST-client plumbing that
// is genuinely identical across internal/githubapp, internal/gitlabapp,
// and internal/bitbucketapp: sending a built request and turning its
// response into either a decoded value or a uniform API error. Request
// construction (auth scheme, headers, pagination shape) stays in each
// provider's own package, since that is exactly where the three
// providers' real, non-coincidental differences live.
package gitprovider

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/netclient"
)

// IsRateLimited reports whether err is a provider API error caused by rate
// limiting, and the Retry-After value it carried, if any.
func IsRateLimited(err error) (retryAfter string, ok bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.RateLimited {
		return apiErr.RetryAfter, true
	}
	return "", false
}

func rateLimited(resp *http.Response, body string) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if resp.StatusCode != http.StatusForbidden {
		return false
	}
	return resp.Header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(strings.ToLower(body), "rate limit")
}

// GiteaHeadRepo returns the repository a Gitea or Forgejo pull request's code
// comes from, or "" when unproven, which callers treat as a fork. An AGit push
// needs only read access, yet reports the base repository as its head: only its
// refs/pull/ head ref gives it away.
func GiteaHeadRepo(headRef, headRepo string) string {
	if strings.HasPrefix(headRef, "refs/pull/") {
		return ""
	}
	return headRepo
}

// MaxErrorBodySnippet caps how much of a non-2xx response body an
// APIError retains, so a misbehaving upstream can't inflate a log line
// unboundedly.
const MaxErrorBodySnippet = 512

// APIError is returned for any non-2xx response from a git provider's
// REST API. Prefix and API identify the caller (e.g. "gitlabapp",
// "gitlab") so Error() reproduces that client's own message shape.
type APIError struct {
	Prefix     string
	API        string
	StatusCode int
	Body       string
	// RetryAfter is the response's Retry-After header, empty when absent.
	RetryAfter string
	// RateLimited is true for a 429, or a 403 the provider marks as rate
	// limited (an exhausted X-RateLimit-Remaining or a "rate limit" body).
	RateLimited bool
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s api returned %d: %s", e.Prefix, e.API, e.StatusCode, e.Body)
}

// ResponseError reads a refused response into an APIError. The caller closes the body.
func ResponseError(resp *http.Response, prefix, api string) *APIError {
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBodySnippet))
	return &APIError{
		Prefix: prefix, API: api, StatusCode: resp.StatusCode, Body: string(snippet),
		RetryAfter:  resp.Header.Get("Retry-After"),
		RateLimited: rateLimited(resp, string(snippet)),
	}
}

// Execute sends req and, on a 2xx response, decodes its body into out
// (skipped when out is nil). prefix and api identify the caller for both
// wrapped errors and a returned *APIError's own message; label is the
// method/URL text those wrapped errors describe, since GitHub's own
// caller wraps a relative path while GitLab's and Bitbucket's wrap a full
// URL.
func Execute(client *http.Client, req *http.Request, prefix, api, label string, out any) error {
	_, _, err := ExecuteETag(client, req, prefix, api, label, "", out)
	return err
}

// ExecuteETag is Execute with conditional-request support: a non-empty
// etag is sent as If-None-Match, a 304 reply returns notModified true with
// out untouched, and the response's own ETag is returned for the next call.
func ExecuteETag(client *http.Client, req *http.Request, prefix, api, label, etag string, out any) (newETag string, notModified bool, err error) {
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req) //nolint:gosec // req's URL was built by the caller from its own operator-configured API host, not attacker-controlled input
	if err != nil {
		return "", false, fmt.Errorf("%s: request %s: %w", prefix, label, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusNotModified && etag != "" {
		return etag, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, ResponseError(resp, prefix, api)
	}
	if out == nil {
		return resp.Header.Get("ETag"), false, nil
	}
	if err := netclient.DecodeJSON(resp.Body, out); err != nil {
		return "", false, fmt.Errorf("%s: decode response for %s: %w", prefix, label, err)
	}
	return resp.Header.Get("ETag"), false, nil
}

// Comment is one pull request comment as the preview upsert sees it.
type Comment struct {
	ID   int64
	Body string
}

// MaxCommentPages bounds how many pages a comment lookup walks, so a PR
// with a huge thread cannot turn one status update into unbounded requests.
const MaxCommentPages = 10

// CommentPageSize is the page size every provider's comment listing asks for.
const CommentPageSize = 100

// IsNotFound reports whether err is a provider 404, meaning the resource
// (typically a comment an operator deleted) no longer exists.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}
