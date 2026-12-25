// Package gitlabapp implements OAuth2 and the small slice of GitLab's
// REST API this control plane needs once connected.
//
// Methods take instanceURL explicitly rather than baking one into the
// Client, since GitLab is commonly self-hosted and not fixed like
// api.github.com.
package gitlabapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// Client is a small, purpose-built GitLab REST/OAuth client, not a
// general-purpose GitLab SDK.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a Client with a bounded per-request timeout, the
// same reasoning internal/githubapp.NewClient's own doc comment gives.
func NewClient() *Client {
	// Use an SSRF-guarded client to ensure user-supplied instance URLs
	// cannot be used to dial internal services or cloud metadata.
	client := gitprovider.NewGuardedClient()
	return &Client{HTTP: client}
}

// apiError is gitlabapp's own name for the shared gitprovider.APIError,
// kept as a distinct type so callers and tests can refer to it without
// importing internal/gitprovider directly.
type apiError = gitprovider.APIError

const (
	errPrefix = "gitlabapp"
	apiName   = "gitlab"
)

func apiBaseURL(instanceURL string) string {
	return strings.TrimRight(instanceURL, "/") + "/api/v4"
}

func (c *Client) do(ctx context.Context, method, fullURL, authHeader string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body) //nolint:gosec // fullURL is built from the saved instance URL and sent through the netguard client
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
	CreatedAt    int64  `json:"created_at"`
}

// expiryMargin is subtracted from a freshly minted token's own reported
// expiry, so a caller that checks "is this still valid" a few seconds
// before actually using it doesn't lose a race against the token
// expiring mid-request.
const expiryMargin = 30 * time.Second

func toTokens(resp tokenResponse) Tokens {
	var expiresAt time.Time
	if resp.ExpiresIn > 0 {
		created := time.Unix(resp.CreatedAt, 0)
		if resp.CreatedAt == 0 {
			created = time.Now()
		}
		expiresAt = created.Add(time.Duration(resp.ExpiresIn) * time.Second).Add(-expiryMargin)
	}
	return Tokens{AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken, ExpiresAt: expiresAt}
}

// ExchangeCode exchanges an OAuth authorization code for an access
// token, GitLab's documented POST {instance}/oauth/token grant_type
// "authorization_code" (docs.gitlab.com/ee/api/oauth2.html).
func (c *Client) ExchangeCode(ctx context.Context, instanceURL, clientID, clientSecret, redirectURI, code, codeVerifier string) (Tokens, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	return c.token(ctx, instanceURL, form)
}

// RefreshToken exchanges a still-valid refresh token for a new access
// token, GitLab's grant_type "refresh_token" on the same endpoint
// ExchangeCode uses.
func (c *Client) RefreshToken(ctx context.Context, instanceURL, clientID, clientSecret, refreshToken string) (Tokens, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"refresh_token": {refreshToken},
	}
	return c.token(ctx, instanceURL, form)
}

func (c *Client) token(ctx context.Context, instanceURL string, form url.Values) (Tokens, error) {
	tokenURL := strings.TrimRight(instanceURL, "/") + "/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, fmt.Errorf("%s: build token request: %w", errPrefix, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var out tokenResponse
	if err := gitprovider.Execute(c.HTTP, req, errPrefix, apiName, http.MethodPost+" "+tokenURL, &out); err != nil {
		return Tokens{}, err
	}
	return toTokens(out), nil
}

// RevokeToken revokes an access or refresh token at the instance, ending the
// grant. GitLab answers 200 even for an already revoked token.
func (c *Client) RevokeToken(ctx context.Context, instanceURL, clientID, clientSecret, token string) error {
	form := url.Values{"client_id": {clientID}, "client_secret": {clientSecret}, "token": {token}}
	revokeURL := strings.TrimRight(instanceURL, "/") + "/oauth/revoke"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, revokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%s: build revoke request: %w", errPrefix, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return gitprovider.Execute(c.HTTP, req, errPrefix, apiName, http.MethodPost+" "+revokeURL, nil)
}

// Project is one GitLab project accessible to the connected account, the
// subset of GitLab's Project object this control plane's project picker
// and "use as source" action need.
type Project struct {
	ID                int64
	Name              string
	PathWithNamespace string
	HTTPURLToRepo     string
	DefaultBranch     string
	Visibility        string
	WebURL            string
	Archived          bool
	Fork              bool
}

type projectResponse struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	PathWithNamespace string `json:"path_with_namespace"`
	HTTPURLToRepo     string `json:"http_url_to_repo"`
	DefaultBranch     string `json:"default_branch"`
	Visibility        string `json:"visibility"`
	WebURL            string `json:"web_url"`
	Archived          bool   `json:"archived"`
	ForkedFrom        *struct {
		ID int64 `json:"id"`
	} `json:"forked_from_project"`
}

func toProject(r projectResponse) Project {
	return Project{
		ID: r.ID, Name: r.Name, PathWithNamespace: r.PathWithNamespace, HTTPURLToRepo: r.HTTPURLToRepo,
		DefaultBranch: r.DefaultBranch, Visibility: r.Visibility, WebURL: r.WebURL,
		Archived: r.Archived, Fork: r.ForkedFrom != nil,
	}
}

// listPerPage and listPageCap mirror internal/githubapp.Client's own
// pagination constants and reasoning exactly.
const (
	listPerPage = 100
	listPageCap = 20
)

// ListProjects lists projects the token's account is at least a member
// of, page by page until GitLab runs out or the MaxItems cap is reached.
func (c *Client) ListProjects(ctx context.Context, instanceURL, accessToken string, opts gitprovider.ListOptions) ([]Project, gitprovider.ListResult, error) {
	var (
		out []Project
		res gitprovider.ListResult
	)
	for page := 1; ; page++ {
		var resp []projectResponse
		u := fmt.Sprintf("%s/projects?membership=true&order_by=last_activity_at&per_page=%d&page=%d",
			apiBaseURL(instanceURL), listPerPage, page)
		err := gitprovider.WithRetry(ctx, opts.Retry, "gitlab", func() error {
			resp = nil
			return c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp)
		})
		if err != nil {
			return nil, gitprovider.ListResult{}, err
		}
		for _, p := range resp {
			out = append(out, toProject(p))
		}
		if len(resp) < listPerPage {
			break
		}
		if opts.Reached(len(out)) {
			res.Truncated = true
			break
		}
	}
	return out, res, nil
}

// GetProject looks up a single project by ID.
func (c *Client) GetProject(ctx context.Context, instanceURL, accessToken string, projectID int64) (Project, error) {
	var resp projectResponse
	u := apiBaseURL(instanceURL) + "/projects/" + strconv.FormatInt(projectID, 10)
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
		return Project{}, err
	}
	return toProject(resp), nil
}

// Branch is one branch of one project.
type Branch struct {
	Name      string
	CommitSHA string
}

type branchResponse struct {
	Name   string `json:"name"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}

// ListBranches lists every branch of projectID, across as many pages as
// GitLab returns full pages for, the same pagination shape ListProjects
// uses.
func (c *Client) ListBranches(ctx context.Context, instanceURL, accessToken string, projectID int64) ([]Branch, error) {
	var out []Branch
	for page := 1; page <= listPageCap; page++ {
		var resp []branchResponse
		u := fmt.Sprintf("%s/projects/%s/repository/branches?per_page=%d&page=%d",
			apiBaseURL(instanceURL), strconv.FormatInt(projectID, 10), listPerPage, page)
		if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
			return nil, err
		}
		for _, b := range resp {
			out = append(out, Branch{Name: b.Name, CommitSHA: b.Commit.ID})
		}
		if len(resp) < listPerPage {
			break
		}
	}
	return out, nil
}

type createWebhookRequest struct {
	URL                   string `json:"url"`
	PushEvents            bool   `json:"push_events"`
	TagPushEvents         bool   `json:"tag_push_events"`
	MergeRequestsEvents   bool   `json:"merge_requests_events"`
	NoteEvents            bool   `json:"note_events"`
	ReleasesEvents        bool   `json:"releases_events"`
	Token                 string `json:"token"`
	EnableSSLVerification bool   `json:"enable_ssl_verification"`
}

// CreateProjectWebhook registers a push- and merge-request-events
// webhook on projectID pointed at hookURL, authenticated by GitLab's
// own X-Gitlab-Token scheme (secretToken echoed back on every
// delivery, not an HMAC signature the way GitHub's webhooks work).
// merge_requests_events must be requested explicitly: without it
// GitLab never sends the "Merge Request Hook" delivery
// internal/webhook's GitLab pull-request parsing expects, so preview
// environments would silently never trigger for a connected project.
// note_events carries the merge request comments that comment commands read.
func (c *Client) CreateProjectWebhook(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL, secretToken string) error {
	body, err := json.Marshal(createWebhookRequest{
		URL: hookURL, PushEvents: true, TagPushEvents: true, MergeRequestsEvents: true, NoteEvents: true, ReleasesEvents: true, Token: secretToken, EnableSSLVerification: true,
	})
	if err != nil {
		return fmt.Errorf("gitlabapp: marshal webhook request: %w", err)
	}
	u := apiBaseURL(instanceURL) + "/projects/" + strconv.FormatInt(projectID, 10) + "/hooks"
	return c.do(ctx, http.MethodPost, u, "Bearer "+accessToken, bytes.NewReader(body), nil)
}

// projectWebhookIDs lists the hooks of projectID that point at hookURL.
func (c *Client) projectWebhookIDs(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL string) ([]int64, error) {
	var out []int64
	for page := 1; page <= listPageCap; page++ {
		var resp []struct {
			ID  int64  `json:"id"`
			URL string `json:"url"`
		}
		u := fmt.Sprintf("%s/projects/%d/hooks?per_page=%d&page=%d", apiBaseURL(instanceURL), projectID, listPerPage, page)
		if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
			return nil, err
		}
		for _, h := range resp {
			if h.URL == hookURL {
				out = append(out, h.ID)
			}
		}
		if len(resp) < listPerPage {
			break
		}
	}
	return out, nil
}

// HasProjectWebhook reports whether a hook of projectID already points at hookURL.
func (c *Client) HasProjectWebhook(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL string) (bool, error) {
	ids, err := c.projectWebhookIDs(ctx, instanceURL, accessToken, projectID, hookURL)
	return len(ids) > 0, err
}

// DeleteProjectWebhook removes the hooks pointing at hookURL; it is a no-op when none exists.
func (c *Client) DeleteProjectWebhook(ctx context.Context, instanceURL, accessToken string, projectID int64, hookURL string) error {
	ids, err := c.projectWebhookIDs(ctx, instanceURL, accessToken, projectID, hookURL)
	if err != nil {
		return err
	}
	for _, id := range ids {
		u := fmt.Sprintf("%s/projects/%d/hooks/%d", apiBaseURL(instanceURL), projectID, id)
		if err := c.do(ctx, http.MethodDelete, u, "Bearer "+accessToken, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// encodedProjectID escapes projectPath ("namespace/project" or
// "namespace/subgroup/project") into GitLab's own documented "id" path
// parameter shape: each segment individually percent-encoded, joined by
// the literal sequence "%2F" rather than a real "/", since GitLab's
// router treats a real "/" in this segment as more path segments, not
// part of the project identifier (docs.gitlab.com/api/rest/#namespaced-paths).
func encodedProjectID(projectPath string) string {
	parts := strings.Split(projectPath, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "%2F")
}

type createNoteRequest struct {
	Body string `json:"body"`
}

// CommitState is GitLab's own documented "state" enum for
// POST .../statuses/{sha}.
type CommitState string

const (
	// CommitStatePending marks a commit status as still in progress.
	CommitStatePending CommitState = "pending"
	// CommitStateSuccess marks a commit status as succeeded.
	CommitStateSuccess CommitState = "success"
	// CommitStateFailed marks a commit status as failed.
	CommitStateFailed CommitState = "failed"
)

type createCommitStatusRequest struct {
	State       string `json:"state"`
	TargetURL   string `json:"target_url,omitempty"`
	Description string `json:"description,omitempty"`
	Name        string `json:"name,omitempty"`
}

// CreateCommitStatus sets a commit status on sha of projectPath
// ("namespace/project"), authenticated with an OAuth access token the
// same way CreateProjectWebhook is. name is GitLab's own label to
// differentiate one status from another on the same commit
// (docs.gitlab.com/api/commits/#set-the-pipeline-status-of-a-commit),
// the same role GitHub's own "context" plays.
func (c *Client) CreateCommitStatus(ctx context.Context, instanceURL, accessToken, projectPath, sha string, state CommitState, targetURL, description, name string) error {
	payload, err := json.Marshal(createCommitStatusRequest{
		State: string(state), TargetURL: targetURL, Description: description, Name: name,
	})
	if err != nil {
		return fmt.Errorf("gitlabapp: marshal commit status request: %w", err)
	}
	u := fmt.Sprintf("%s/projects/%s/statuses/%s", apiBaseURL(instanceURL), encodedProjectID(projectPath), url.PathEscape(sha))
	return c.do(ctx, http.MethodPost, u, "Bearer "+accessToken, bytes.NewReader(payload), nil)
}

// Account is the authenticated user behind an access token.
type Account struct {
	ID    string
	Login string
}

// TokenInfo is what GitLab reports about a personal, project or group access token.
type TokenInfo struct {
	Name       string
	Scopes     []string
	ExpiresAt  string
	LastUsedAt string
}

// TokenInfo reads the scopes of the token itself (GitLab 15.5 and newer).
func (c *Client) TokenInfo(ctx context.Context, instanceURL, accessToken string) (TokenInfo, error) {
	var resp struct {
		Name       string   `json:"name"`
		Scopes     []string `json:"scopes"`
		ExpiresAt  string   `json:"expires_at"`
		LastUsedAt string   `json:"last_used_at"`
	}
	if err := c.do(ctx, http.MethodGet, apiBaseURL(instanceURL)+"/personal_access_tokens/self", "Bearer "+accessToken, nil, &resp); err != nil {
		return TokenInfo{}, err
	}
	return TokenInfo{Name: resp.Name, Scopes: resp.Scopes, ExpiresAt: resp.ExpiresAt, LastUsedAt: resp.LastUsedAt}, nil
}

// RotateSelf replaces the calling personal access token (needs the self_rotate scope).
// The old token stops working at once; the new secret is returned once, with its expiry date.
func (c *Client) RotateSelf(ctx context.Context, instanceURL, accessToken string, expiresAt time.Time) (token, newExpiry string, err error) {
	var resp struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	endpoint := apiBaseURL(instanceURL) + "/personal_access_tokens/self/rotate"
	if !expiresAt.IsZero() {
		endpoint += "?expires_at=" + expiresAt.UTC().Format("2006-01-02")
	}
	if err := c.do(ctx, http.MethodPost, endpoint, "Bearer "+accessToken, nil, &resp); err != nil {
		return "", "", err
	}
	return resp.Token, resp.ExpiresAt, nil
}

// OAuthTokenInfo reads the scopes and lifetime of an OAuth access token.
func (c *Client) OAuthTokenInfo(ctx context.Context, instanceURL, accessToken string) (TokenInfo, error) {
	var resp struct {
		Scopes    []string `json:"scope"`
		ExpiresIn int64    `json:"expires_in"`
		CreatedAt int64    `json:"created_at"`
	}
	u := strings.TrimRight(instanceURL, "/") + "/oauth/token/info"
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
		return TokenInfo{}, err
	}
	info := TokenInfo{Scopes: resp.Scopes}
	if resp.CreatedAt > 0 && resp.ExpiresIn > 0 {
		info.ExpiresAt = time.Unix(resp.CreatedAt+resp.ExpiresIn, 0).UTC().Format(time.RFC3339)
	}
	return info, nil
}

// ListGroups returns the full paths of up to limit groups the token's user belongs to.
// more is true when GitLab holds further groups past the limit.
func (c *Client) ListGroups(ctx context.Context, instanceURL, accessToken string, limit int) (paths []string, more bool, err error) {
	var resp []struct {
		FullPath string `json:"full_path"`
	}
	u := fmt.Sprintf("%s/groups?min_access_level=10&order_by=path&per_page=%d", apiBaseURL(instanceURL), limit+1)
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
		return nil, false, err
	}
	for _, g := range resp {
		paths = append(paths, g.FullPath)
	}
	if len(paths) > limit {
		return paths[:limit], true, nil
	}
	return paths, false, nil
}

// CurrentUser returns the user an access token belongs to.
func (c *Client) CurrentUser(ctx context.Context, instanceURL, accessToken string) (Account, error) {
	var resp struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if err := c.do(ctx, http.MethodGet, apiBaseURL(instanceURL)+"/user", "Bearer "+accessToken, nil, &resp); err != nil {
		return Account{}, err
	}
	return Account{ID: strconv.FormatInt(resp.ID, 10), Login: resp.Username}, nil
}
