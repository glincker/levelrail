// Package bitbucketapp implements OAuth2 and the small slice of
// Bitbucket Cloud's REST API this control plane needs once connected.
//
// Bitbucket Cloud only: no instance URL parameter anywhere in this
// package, unlike internal/gitlabapp. Bitbucket Server/Data Center has
// no OAuth-consumer equivalent and is out of scope
// (docs/design/git-provider-integrations.md section 3); a Data Center
// repo can still be connected today through the existing generic
// deploy-token path (PUT /api/v1/apps/{name}/git-source).
package bitbucketapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
)

const (
	defaultOAuthTokenURL = "https://bitbucket.org/site/oauth2/access_token" //nolint:gosec // a public endpoint URL, not a credential
	defaultAPIBaseURL    = "https://api.bitbucket.org/2.0"
)

// Client is a small, purpose-built Bitbucket Cloud REST/OAuth client,
// not a general-purpose Bitbucket SDK. TokenURL/APIBaseURL are
// overridable, the same "tests point this at an httptest.Server"
// pattern internal/githubapp.Client's own BaseURL field establishes:
// production code always leaves them empty and gets the real Bitbucket
// Cloud hosts.
type Client struct {
	HTTP       *http.Client
	TokenURL   string
	APIBaseURL string
}

// NewClient returns a Client with a bounded per-request timeout, the
// same reasoning internal/githubapp.NewClient's own doc comment gives.
func NewClient() *Client {
	client := gitprovider.NewGuardedClient()
	return &Client{HTTP: client}
}

func (c *Client) tokenURL() string {
	if c.TokenURL != "" {
		return c.TokenURL
	}
	return defaultOAuthTokenURL
}

func (c *Client) apiBaseURL() string {
	if c.APIBaseURL != "" {
		return c.APIBaseURL
	}
	return defaultAPIBaseURL
}

// apiError is bitbucketapp's own name for the shared
// gitprovider.APIError, kept as a distinct type so callers and tests can
// refer to it without importing internal/gitprovider directly.
type apiError = gitprovider.APIError

const (
	errPrefix = "bitbucketapp"
	apiName   = "bitbucket"
)

func (c *Client) do(ctx context.Context, method, fullURL, authHeader string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return fmt.Errorf("%s: build request: %w", errPrefix, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	return gitprovider.Execute(c.HTTP, req, errPrefix, apiName, method+" "+fullURL, out)
}

// Tokens is ExchangeCode's and RefreshToken's shared result.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// expiryMargin mirrors internal/gitlabapp's own constant and reasoning:
// subtracted from a freshly minted token's reported expiry so a caller
// checking "is this still valid" moments before use doesn't lose a race
// against the token expiring mid-request. Bitbucket's own access tokens
// live only 2 hours (docs/design/git-provider-integrations.md section
// 3), materially shorter than GitHub's ~1h installation tokens or
// GitLab's own, so refresh here is the normal path, not an edge case.
const expiryMargin = 30 * time.Second

func toTokens(resp tokenResponse) Tokens {
	var expiresAt time.Time
	if resp.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(resp.ExpiresIn) * time.Second).Add(-expiryMargin)
	}
	return Tokens{AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken, ExpiresAt: expiresAt}
}

// basicAuth builds the Authorization header Bitbucket's own OAuth2 token
// endpoint requires: HTTP Basic with the OAuth consumer's key and secret,
// not a form field the way GitLab's ExchangeCode sends client_id/
// client_secret (https://developer.atlassian.com/cloud/bitbucket/oauth-2/).
func basicAuth(key, secret string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"+secret))
}

// ExchangeCode exchanges an OAuth authorization code for an access
// token.
func (c *Client) ExchangeCode(ctx context.Context, key, secret, code string) (Tokens, error) {
	form := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {code},
	}
	return c.token(ctx, key, secret, form)
}

// RefreshToken exchanges a still-valid refresh token for a new access
// token.
func (c *Client) RefreshToken(ctx context.Context, key, secret, refreshToken string) (Tokens, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}
	return c.token(ctx, key, secret, form)
}

func (c *Client) token(ctx context.Context, key, secret string, form url.Values) (Tokens, error) {
	tokenURL := c.tokenURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, fmt.Errorf("%s: build token request: %w", errPrefix, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", basicAuth(key, secret))

	var out tokenResponse
	if err := gitprovider.Execute(c.HTTP, req, errPrefix, apiName, http.MethodPost+" "+tokenURL, &out); err != nil {
		return Tokens{}, err
	}
	return toTokens(out), nil
}

// Repo is one Bitbucket repository accessible to the connected account,
// the subset of Bitbucket's Repository object this control plane's repo
// picker and "use as source" action need. FullName ("workspace/repo_slug")
// is the identifier callers pass back to GetRepo/ListBranches/
// CreateWebhook: Bitbucket has no separate numeric ID in the sense
// GitLab's Project.ID is used here.
type Repo struct {
	FullName      string
	Name          string
	Private       bool
	DefaultBranch string
	CloneURL      string
	WebURL        string
	Fork          bool
}

type repoLinkHref struct {
	Href string `json:"href"`
}

type repoResponse struct {
	FullName   string `json:"full_name"`
	Name       string `json:"name"`
	IsPrivate  bool   `json:"is_private"`
	MainBranch struct {
		Name string `json:"name"`
	} `json:"mainbranch"`
	Links struct {
		HTML  repoLinkHref `json:"html"`
		Clone []cloneLink  `json:"clone"`
	} `json:"links"`
	Parent *struct {
		FullName string `json:"full_name"`
	} `json:"parent"`
}

type cloneLink struct {
	Name string `json:"name"`
	Href string `json:"href"`
}

func toRepo(r repoResponse) Repo {
	repo := Repo{
		FullName:      r.FullName,
		Name:          r.Name,
		Private:       r.IsPrivate,
		DefaultBranch: r.MainBranch.Name,
		WebURL:        r.Links.HTML.Href,
		Fork:          r.Parent != nil,
	}
	for _, link := range r.Links.Clone {
		if link.Name == "https" {
			repo.CloneURL = link.Href
			break
		}
	}
	if repo.CloneURL == "" {
		repo.CloneURL = "https://bitbucket.org/" + r.FullName + ".git"
	}
	return repo
}

// listPageCap bounds how many pages ListRepos/ListBranches will ever
// follow, the same safety-valve reasoning internal/githubapp.Client's
// own listPageCap gives, sized for Bitbucket's smaller default page
// size (10, vs GitHub/GitLab's 100): 20 pages * up to 100 requested
// per_page covers the same realistic ceiling.
const listPageCap = 20

const (
	bearerPrefix    = "Bearer "
	repositoriesAPI = "/repositories/"
)

// authValue builds the Authorization header for a stored credential. An
// "email:token" pair is a Bitbucket API token (Basic); anything else is an
// OAuth or access token (Bearer).
func authValue(credential string) string {
	if strings.Contains(credential, ":") {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
	}
	return bearerPrefix + credential
}

type pagedRepoResponse struct {
	Values []repoResponse `json:"values"`
	Next   string         `json:"next"`
}

// ListRepos lists repositories the token's account is at least a member
// of. Bitbucket paginates by an opaque "next" URL in the response body:
// each iteration follows it until it is absent or the MaxItems cap is hit.
func (c *Client) ListRepos(ctx context.Context, accessToken string, opts gitprovider.ListOptions) ([]Repo, gitprovider.ListResult, error) {
	var (
		out []Repo
		res gitprovider.ListResult
	)
	next := c.apiBaseURL() + "/repositories?role=member&pagelen=100"
	for next != "" {
		var resp pagedRepoResponse
		err := gitprovider.WithRetry(ctx, opts.Retry, "bitbucket", func() error {
			resp = pagedRepoResponse{}
			return c.do(ctx, http.MethodGet, next, authValue(accessToken), nil, &resp)
		})
		if err != nil {
			return nil, gitprovider.ListResult{}, err
		}
		for _, r := range resp.Values {
			out = append(out, toRepo(r))
		}
		next = resp.Next
		if next != "" && opts.Reached(len(out)) {
			res.Truncated = true
			break
		}
	}
	return out, res, nil
}

// GetRepo looks up a single repository by its "workspace/repo_slug"
// full name.
func (c *Client) GetRepo(ctx context.Context, accessToken, fullName string) (Repo, error) {
	var resp repoResponse
	u := c.apiBaseURL() + repositoriesAPI + fullName
	if err := c.do(ctx, http.MethodGet, u, authValue(accessToken), nil, &resp); err != nil {
		return Repo{}, err
	}
	return toRepo(resp), nil
}

// Branch is one branch of one repository.
type Branch struct {
	Name      string
	CommitSHA string
}

type branchResponse struct {
	Name   string `json:"name"`
	Target struct {
		Hash string `json:"hash"`
	} `json:"target"`
}

type pagedBranchResponse struct {
	Values []branchResponse `json:"values"`
	Next   string           `json:"next"`
}

// ListBranches lists every branch of fullName ("workspace/repo_slug"),
// the same cursor-pagination shape ListRepos follows.
func (c *Client) ListBranches(ctx context.Context, accessToken, fullName string) ([]Branch, error) {
	var out []Branch
	next := c.apiBaseURL() + repositoriesAPI + fullName + "/refs/branches?pagelen=100"
	for page := 0; page < listPageCap && next != ""; page++ {
		var resp pagedBranchResponse
		if err := c.do(ctx, http.MethodGet, next, authValue(accessToken), nil, &resp); err != nil {
			return nil, err
		}
		for _, b := range resp.Values {
			out = append(out, Branch{Name: b.Name, CommitSHA: b.Target.Hash})
		}
		next = resp.Next
	}
	return out, nil
}

type createWebhookRequest struct {
	Description string   `json:"description"`
	URL         string   `json:"url"`
	Active      bool     `json:"active"`
	Events      []string `json:"events"`
	Secret      string   `json:"secret"`
}

// CreateRepoWebhook registers a repo:push and pullrequest:* webhook on
// fullName ("workspace/repo_slug") pointed at hookURL, with secret set
// as the value Bitbucket signs each delivery's X-Hub-Signature header
// with (HMAC-SHA256, the same header name GitHub uses for its own
// SHA-1 predecessor, see internal/api/git_webhook.go's own
// verification branch for the distinction). Each pull request event
// key must be requested explicitly: without them Bitbucket never
// delivers the events internal/webhook's Bitbucket pull-request
// parsing expects, so preview environments would silently never
// trigger for a connected repo.
func (c *Client) CreateRepoWebhook(ctx context.Context, accessToken, fullName, hookURL, secret string) error {
	body, err := json.Marshal(createWebhookRequest{ //nolint:gosec // secret is sent to Bitbucket to configure delivery signing, not a leaked credential
		Description: "Levelrail push deploy",
		URL:         hookURL,
		Active:      true,
		Events:      []string{"repo:push", "pullrequest:created", "pullrequest:updated", "pullrequest:fulfilled", "pullrequest:rejected", "pullrequest:comment_created"},
		Secret:      secret,
	})
	if err != nil {
		return fmt.Errorf("bitbucketapp: marshal webhook request: %w", err)
	}
	u := c.apiBaseURL() + repositoriesAPI + fullName + "/hooks"
	return c.do(ctx, http.MethodPost, u, authValue(accessToken), bytes.NewReader(body), nil)
}

// repoWebhookIDs lists the hooks of fullName that point at hookURL.
func (c *Client) repoWebhookIDs(ctx context.Context, accessToken, fullName, hookURL string) ([]string, error) {
	var out []string
	next := c.apiBaseURL() + repositoriesAPI + fullName + "/hooks?pagelen=100"
	for page := 0; page < listPageCap && next != ""; page++ {
		var resp struct {
			Values []struct {
				UUID string `json:"uuid"`
				URL  string `json:"url"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := c.do(ctx, http.MethodGet, next, authValue(accessToken), nil, &resp); err != nil {
			return nil, err
		}
		for _, h := range resp.Values {
			if h.URL == hookURL {
				out = append(out, h.UUID)
			}
		}
		next = resp.Next
	}
	return out, nil
}

// HasRepoWebhook reports whether a hook of fullName already points at hookURL.
func (c *Client) HasRepoWebhook(ctx context.Context, accessToken, fullName, hookURL string) (bool, error) {
	ids, err := c.repoWebhookIDs(ctx, accessToken, fullName, hookURL)
	return len(ids) > 0, err
}

// DeleteRepoWebhook removes the hooks pointing at hookURL; it is a no-op when none exists.
func (c *Client) DeleteRepoWebhook(ctx context.Context, accessToken, fullName, hookURL string) error {
	ids, err := c.repoWebhookIDs(ctx, accessToken, fullName, hookURL)
	if err != nil {
		return err
	}
	for _, id := range ids {
		u := c.apiBaseURL() + repositoriesAPI + fullName + "/hooks/" + url.PathEscape(id)
		if err := c.do(ctx, http.MethodDelete, u, authValue(accessToken), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

type createPRCommentContent struct {
	Raw string `json:"raw"`
}

type createPRCommentRequest struct {
	Content createPRCommentContent `json:"content"`
}

// BuildStatusState is Bitbucket's own documented "state" enum for
// POST .../commit/{commit}/statuses/build.
type BuildStatusState string

const (
	// BuildStatusInProgress marks a build status as still in progress.
	BuildStatusInProgress BuildStatusState = "INPROGRESS"
	// BuildStatusSuccessful marks a build status as succeeded.
	BuildStatusSuccessful BuildStatusState = "SUCCESSFUL"
	// BuildStatusFailed marks a build status as failed.
	BuildStatusFailed BuildStatusState = "FAILED"
)

type createBuildStatusRequest struct {
	Key         string `json:"key"`
	State       string `json:"state"`
	URL         string `json:"url"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// CreateCommitBuildStatus sets a build status on commit of fullName
// ("workspace/repo_slug"), authenticated the same way
// CreatePullRequestComment is. key identifies this status distinctly
// from any other build system posting to the same commit
// (support.atlassian.com/bitbucket-cloud/docs/build-status-for-commits),
// the same role GitHub's own "context" plays; repeat calls with the same
// key update the existing status rather than adding a new one.
func (c *Client) CreateCommitBuildStatus(ctx context.Context, accessToken, fullName, commit string, state BuildStatusState, targetURL, description, key string) error {
	payload, err := json.Marshal(createBuildStatusRequest{
		Key: key, State: string(state), URL: targetURL, Name: key, Description: description,
	})
	if err != nil {
		return fmt.Errorf("bitbucketapp: marshal build status request: %w", err)
	}
	u := c.apiBaseURL() + repositoriesAPI + fullName + "/commit/" + url.PathEscape(commit) + "/statuses/build"
	return c.do(ctx, http.MethodPost, u, authValue(accessToken), bytes.NewReader(payload), nil)
}

// Account is the authenticated user behind an access token.
type Account struct {
	ID    string
	Login string
}

// CurrentUser returns the user an access token belongs to. It needs the
// account scope on the OAuth consumer.
func (c *Client) CurrentUser(ctx context.Context, accessToken string) (Account, error) {
	var resp struct {
		AccountID   string `json:"account_id"`
		UUID        string `json:"uuid"`
		Nickname    string `json:"nickname"`
		DisplayName string `json:"display_name"`
	}
	if err := c.do(ctx, http.MethodGet, c.apiBaseURL()+"/user", authValue(accessToken), nil, &resp); err != nil {
		return Account{}, err
	}
	id := resp.AccountID
	if id == "" {
		id = resp.UUID
	}
	login := resp.Nickname
	if login == "" {
		login = resp.DisplayName
	}
	return Account{ID: id, Login: login}, nil
}
