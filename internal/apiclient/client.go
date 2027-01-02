// Package apiclient is the one HTTP client implementation for the
// control plane's versioned API (internal/api, mounted at /api/v1).
// cmd/levelrail-cli and cmd/levelrail-mcp both import this package rather
// than each rolling their own: they are exactly the external callers the
// documented wire contract in internal/api exists for (see
// internal/store/tokens.go's own doc comment on APIToken), so neither
// gets special internal access, only this same bearer-token HTTP client.
// Wire-shape request/response types live in types.go; this file is the
// Client type itself and its methods.
package apiclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/httpx"

	"github.com/glincker/levelrail/internal/ofrep"
	"github.com/glincker/levelrail/internal/version"
)

// Request header names and values shared by every client call.
const (
	headerAuthorization = "Authorization"
	headerContentType   = "Content-Type"
	contentTypeJSON     = "application/json"
	bearerPrefix        = "Bearer "
)

// Client is a minimal HTTP client for the control plane's versioned API
// (internal/api, mounted at /api/v1). It keeps no cookie jar or session
// state: every request is a single bearer-token call, matching how this
// project's own token scheme (internal/api/abilities.go) is meant to be
// used by a non-interactive caller.
type Client struct {
	baseURL string
	token   string
	hc      *http.Client
	// session is set only by WithSessionCookie.
	session   *http.Cookie
	userAgent string
	noAuthFix string
	// rejectedFix is appended to the message of a 401 answered to a request that did carry a token.
	rejectedFix string
	retry       RetryPolicy
	replayKey   func(path string, payload []byte) string
	onReplay    func()
	inProcess   bool
	dryRun      bool
	// timeoutSet records an explicit WithTimeout, which then bounds transfers too.
	timeoutSet bool
	// onWrite runs before each mutating request is built.
	onWrite func()
	sleep   func(context.Context, time.Duration) error
	// onContractWarn receives the Env-Contract-Warning header value of a successful response.
	onContractWarn func(keys string)
	// onServerVersion receives a validated X-Levelrail-Version of a response to an authenticated request.
	onServerVersion func(serverURL, version string)
	// onTokenExpiry receives the expiry the server reports for the token in use when it is near.
	onTokenExpiry func(expires time.Time)
}

// TokenExpiresHeader is sent by the server when the calling token expires soon.
const TokenExpiresHeader = "X-Levelrail-Token-Expires" //nolint:gosec // header name, not a credential

// WithTokenExpiry reports the server's near-expiry notice for the client's own token.
func WithTokenExpiry(fn func(expires time.Time)) Option {
	return func(c *Client) { c.onTokenExpiry = fn }
}

// ServerVersionHeader is sent by the server on responses to authenticated requests.
const ServerVersionHeader = "X-Levelrail-Version"

// WithServerVersion learns the server version from responses without any extra request.
func WithServerVersion(fn func(serverURL, version string)) Option {
	return func(c *Client) { c.onServerVersion = fn }
}

// CleanServerVersion is version.CleanServer, kept for API client callers.
func CleanServerVersion(v string) string { return version.CleanServer(v) }

// EnvContractWarningHeader is set by a write or deploy that proceeded despite an unmet env contract.
const EnvContractWarningHeader = "Env-Contract-Warning"

// WithEnvContractWarning reports an env contract warning from any successful response.
func WithEnvContractWarning(fn func(keys string)) Option {
	return func(c *Client) { c.onContractWarn = fn }
}

// Option configures a Client at construction time. See WithUserAgent.
type Option func(*Client)

// WithUserAgent sets the User-Agent header on every request this Client
// sends, so the control plane's audit log (internal/api's
// clientKindFromUserAgent) can tell which real client made a call rather
// than lumping every bearer-token caller into one bucket. Each of this
// project's own callers passes its own value: cmd/levelrail-cli sets
// "levelrail-cli/<version>", cmd/levelrail-mcp sets
// "levelrail-mcp/<version>".
func WithUserAgent(userAgent string) Option {
	return func(c *Client) { c.userAgent = userAgent }
}

// WithTransport sends every request through rt instead of the network, for an
// in-process caller. It skips server pinning and the process-wide scope headers.
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) { c.hc.Transport = rt; c.inProcess = true }
}

// DryRunError is returned instead of sending a mutating request when the
// client was built WithDryRun. Callers print it and treat it as success.
type DryRunError struct {
	Method, Path string
}

func (e *DryRunError) Error() string {
	return fmt.Sprintf("dry-run: would %s %s (nothing was sent)", e.Method, e.Path)
}

// WithDryRun makes every non-read request return a DryRunError instead of
// reaching the network; GET, HEAD and OPTIONS still go through.
func WithDryRun() Option {
	return func(c *Client) { c.dryRun = true }
}

// WithWriteNotice calls fn before each request that may write; a dry run never calls it.
func WithWriteNotice(fn func()) Option {
	return func(c *Client) { c.onWrite = fn }
}

// RefuseDryRun is the one dry-run rule: a *DryRunError for any request that may write.
// The compose preview is a POST only to carry the file, so it still goes through.
func RefuseDryRun(dryRun bool, method, path string) error {
	if !dryRun || !mayWrite(method, path) {
		return nil
	}
	return &DryRunError{Method: method, Path: path}
}

func mayWrite(method, path string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions && !strings.HasPrefix(path, composePreviewPath)
}

// newRequest builds every hand-made request that may write, so a new method cannot skip the dry-run rule.
func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	if err := RefuseDryRun(c.dryRun, method, path); err != nil {
		return nil, err
	}
	if c.onWrite != nil && mayWrite(method, path) {
		c.onWrite()
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call, not attacker-controlled input
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	return req, nil
}

// WithNoCredentialsFix replaces the message of a 401 answered to a request
// that carried no token, so the caller can name the exact command that fixes it.
func WithNoCredentialsFix(msg string) Option {
	return func(c *Client) { c.noAuthFix = msg }
}

// WithRejectedCredentialFix appends the next step to a 401 answered to a
// request that carried a token, so a revoked or expired login names its fix.
func WithRejectedCredentialFix(msg string) Option {
	return func(c *Client) { c.rejectedFix = msg }
}

// WithTimeout bounds every request of the client; zero or negative keeps the default.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.hc.Timeout = d
			c.timeoutSet = true
		}
	}
}

// NewClient builds a Client. baseURL should not have a trailing slash
// (trimmed defensively if it does). The timeout is long, not the usual
// few seconds a typical REST call would use: POST .../builds is
// synchronous and blocking (internal/api/builds.go's own doc comment),
// and a real Dockerfile build can legitimately take minutes.
func NewClient(baseURL, token string, opts ...Option) *Client {
	registerTLSPin(baseURL, os.Getenv(EnvTLSFingerprint))
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		hc:      &http.Client{Timeout: 15 * time.Minute, Transport: pinTransport{base: scopeTransport{base: LocalPinTransport()}}},
	}
	RefuseOtherOrigins(c.hc)
	for _, opt := range opts {
		opt(c)
	}
	c.hc.Transport = UserAgentTransport(c.hc.Transport, c.userAgent)
	return c
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	_, err := c.doHeaders(ctx, method, path, body, out)
	return err
}

// doHeaders is do plus the response header set, for a caller
// (ListNodesFiltered) that needs a response header such as
// X-Total-Count alongside the decoded body.
func (c *Client) doHeaders(ctx context.Context, method, path string, body, out any) (http.Header, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		payload = b
	}
	// Only the caller's own key permits a retry: an auto key dedupes a later run, it must not resend.
	callerKey := idempotencyKeyFrom(ctx)
	ctx = c.withReplayKey(ctx, method, path, payload)
	autoKeyed := isAutoKeyed(ctx)
	sleep := c.sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	var waited time.Duration
	for attempt := 0; ; attempt++ {
		h, err := c.doOnce(ctx, method, path, payload, out)
		var apiErr *APIError
		if err == nil || !errors.As(err, &apiErr) || attempt >= c.retry.MaxRetries ||
			!retryableStatus(apiErr.StatusCode, method, callerKey) ||
			!retrySafe(method, callerKey) {
			if err == nil && autoKeyed && h.Get(headerIdempotentReplayed) == "true" {
				c.onReplay()
			}
			return h, err
		}
		delay := c.retry.retryDelay(apiErr.RetryAfter, attempt)
		if waited+delay > c.retry.MaxWait {
			return h, err
		}
		if serr := sleep(ctx, delay); serr != nil {
			return h, err
		}
		waited += delay
	}
}

func (c *Client) doOnce(ctx context.Context, method, path string, payload []byte, out any) (http.Header, error) {
	if err := RefuseDryRun(c.dryRun, method, path); err != nil {
		return nil, err
	}
	var reqBody io.Reader
	if payload != nil {
		reqBody = bytes.NewReader(payload)
	}

	if !c.inProcess {
		if err := checkClientCleartext(c.baseURL, os.LookupEnv); err != nil {
			return nil, err
		}
	}
	req, err := c.newRequest(ctx, method, path, reqBody)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set(headerContentType, contentTypeJSON)
	}
	if key := idempotencyKeyFrom(ctx); key != "" {
		if isAutoKeyed(ctx) && !c.inProcess {
			// net/http resends a POST with a canonical Idempotency-Key on a dropped connection, a lowercase name opts out.
			req.Header[strings.ToLower(headerIdempotencyKey)] = []string{key}
		} else {
			req.Header.Set(headerIdempotencyKey, key)
		}
	}
	if rev := ifMatchFrom(ctx); rev != "" {
		req.Header.Set("If-Match", `"`+rev+`"`)
	}
	if otp := stepUpOTPFrom(ctx); otp != "" {
		req.Header.Set(StepUpOTPHeader, otp)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.session != nil {
		req.AddCookie(c.session)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if agent := agentClientFrom(ctx); agent != "" {
		req.Header.Set(AgentClientHeader, agent)
	}
	if call := mcpCallFrom(ctx); call.tool != "" {
		req.Header.Set(MCPToolHeader, call.tool)
		req.Header.Set(MCPArgsHeader, call.args)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(method, c.baseURL+path, "", time.Since(start), err)
		// A transport-level failure (connection refused, DNS, TLS,
		// timeout): deliberately not wrapped in *APIError, so callers
		// can tell "never reached the server" apart from "the server
		// answered with an error" via errors.As, and pick a different
		// exit code / tool-error shape for each.
		return nil, fmt.Errorf("request %s %s: %w%s", method, c.baseURL+path, err, connectHint(err))
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(method, c.baseURL+path, resp.Status, time.Since(start), nil)

	err = decodeResponse(resp, out)
	if err == nil {
		markReplayed(ctx, resp.Header)
	}
	if w := resp.Header.Get(EnvContractWarningHeader); err == nil && w != "" && c.onContractWarn != nil {
		c.onContractWarn(w)
	}
	if v := CleanServerVersion(resp.Header.Get(ServerVersionHeader)); v != "" && c.token != "" && c.onServerVersion != nil {
		c.onServerVersion(c.baseURL, v)
	}
	if exp, perr := time.Parse(time.RFC3339, resp.Header.Get(TokenExpiresHeader)); perr == nil && c.token != "" && c.onTokenExpiry != nil {
		c.onTokenExpiry(exp)
	}
	var apiErr *APIError
	if c.token == "" && c.noAuthFix != "" && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
		apiErr.Message = c.noAuthFix
	}
	if c.token != "" && c.rejectedFix != "" && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
		apiErr.Message += ". " + c.rejectedFix
	}
	return resp.Header, err
}

// decodeResponse reads resp's body, mapping a non-2xx status to
// *APIError and otherwise JSON-decoding into out. Shared by do() and any
// method (DeployCompose) that must build its own *http.Request because
// its body isn't JSON.
func decodeResponse(resp *http.Response, out any) error {
	data, err := httpx.ReadBody(resp.Body)
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var coded apiErrorBody
		_ = json.Unmarshal(data, &coded)
		if coded.RequestID == "" {
			coded.RequestID = resp.Header.Get("X-Request-Id")
		}
		if coded.Code == "" && coded.codeInError() {
			coded.Code = coded.Error
		}
		return &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Code: coded.Code, ReasonCode: coded.ReasonCode, Next: coded.Next, RequestID: coded.RequestID, Fix: coded.fixText(), FixCommand: coded.fixCommand(), MissingVariables: coded.MissingVariables, Issues: coded.Issues, Tags: coded.Tags, Violations: coded.policyViolations(), Firewall: FirewallBlockOf(resp, data)}
	}
	if err := heldForApproval(resp.StatusCode, data); err != nil {
		return err
	}
	if raw, ok := out.(*rawBody); ok {
		raw.data = data
		return nil
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			if isHTML(data) {
				return errors.New(notAPIMessage)
			}
			return fmt.Errorf("decode response body: %w", err)
		}
	}
	return nil
}

// CodeHeldForApproval marks a request the server parked for a person instead of running it.
const CodeHeldForApproval = "held_for_approval"

// heldForApproval turns a held 202 into an error, so no caller reports the action as done.
func heldForApproval(status int, data []byte) error {
	var held struct {
		Held       bool   `json:"held"`
		ApprovalID string `json:"approval_id"`
		Message    string `json:"message"`
	}
	if status != http.StatusAccepted || json.Unmarshal(data, &held) != nil || !held.Held || held.ApprovalID == "" {
		return nil
	}
	return &APIError{StatusCode: status, Code: CodeHeldForApproval, Message: held.Message}
}

// ExtractErrorMessage parses the control plane's {"error": "..."} body
// shape (internal/api/respond.go). A body that doesn't match that shape
// (plain text, an empty body) falls back to the raw text, never an HTML page
// so the caller still sees something, not a blank message. Exported so
// callers with their own hand-rolled request (outside this Client, e.g.
// the CLI's session-cookie authSessionClient) can reuse the same parsing
// rather than duplicating it.
func ExtractErrorMessage(data []byte) string {
	var body apiErrorBody
	if err := json.Unmarshal(data, &body); err == nil && body.Error != "" {
		if body.codeInError() {
			return body.Message
		}
		return body.Error
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "(empty response body)"
	}
	if isHTML(data) {
		return notAPIMessage
	}
	return trimmed
}

// notAPIMessage replaces an HTML page, which tells the reader nothing and floods the terminal.
const notAPIMessage = "the answer is an HTML page, so this is not a Levelrail API (or a proxy in front of it failed); set " + EnvAPIURL + " or pass --api-url to your control plane URL"

func isHTML(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("<"))
}

// retryAfterHeader parses Retry-After as a delay, in seconds or HTTP-date form:
// 0 if absent, malformed or already past, so a caller only sees a value it can trust.
func retryAfterHeader(h http.Header) time.Duration {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		return time.Duration(max(seconds, 0)) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// CreateApp calls POST /api/v1/apps.
func (c *Client) CreateApp(ctx context.Context, req AppResource) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps", req, &out)
	return out, err
}

// GetApp calls GET /api/v1/apps/{name}.
func (c *Client) GetApp(ctx context.Context, name string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name), nil, &out)
	return out, err
}

// ListApps calls GET /api/v1/apps.
func (c *Client) ListApps(ctx context.Context) ([]AppResource, error) {
	var out []AppResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps", nil, &out)
	return out, err
}

// ListAppsOptions pages GET /api/v1/apps, matching the limit/offset
// query params internal/api/apps_list.go's own parseAppListFilter
// already accepts. Both zero means every matching app in one response,
// ListApps's own unpaged behavior.
type ListAppsOptions struct {
	Limit, Offset int
	Environment   string
	Tags          []string
	AnyTag        bool // match any of Tags instead of all
}

// AppsPage is one page of GET /api/v1/apps, returned by ListAppsPage.
// NextOffset is 0 when there is no further page; TotalCount is the
// server's own X-Total-Count header, the full match count before paging.
type AppsPage struct {
	Items      []AppResource
	NextOffset int
	TotalCount int
}

// ListAppsPage calls GET /api/v1/apps with Limit/Offset query params.
// It reads X-Total-Count for NextOffset, which do() discards, so it issues its own request.
// NextOffset, which do() discards once it decodes the JSON body.
func (c *Client) ListAppsPage(ctx context.Context, opts ListAppsOptions) (AppsPage, error) {
	path := "/api/v1/apps"
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Offset > 0 {
		q.Set("offset", strconv.Itoa(opts.Offset))
	}
	if opts.Environment != "" {
		q.Set("environment", opts.Environment)
	}
	for _, t := range opts.Tags {
		q.Add("tag", t)
	}
	if opts.AnyTag {
		q.Set("tag_match", "any")
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call, not attacker-controlled input
	if err != nil {
		return AppsPage{}, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(http.MethodGet, c.baseURL+path, "", time.Since(start), err)
		return AppsPage{}, fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodGet, c.baseURL+path, resp.Status, time.Since(start), nil)

	var items []AppResource
	if err := decodeResponse(resp, &items); err != nil {
		return AppsPage{}, err
	}
	total, _ := strconv.Atoi(resp.Header.Get("X-Total-Count"))
	page := AppsPage{Items: items, TotalCount: total}
	if opts.Limit > 0 && total > opts.Offset+len(items) {
		page.NextOffset = opts.Offset + len(items)
	}
	return page, nil
}

// ListAppStatuses calls GET /api/v1/apps and keeps only each app's name
// and rolled-up status summary.
func (c *Client) ListAppStatuses(ctx context.Context) ([]AppStatusEntry, error) {
	var out []AppStatusEntry
	err := c.do(ctx, http.MethodGet, "/api/v1/apps", nil, &out)
	return out, err
}

// CloneApp calls POST /api/v1/apps/{name}/clone: duplicates name's
// desired state under newName. Domains, secret values, and node
// placement are never copied (see internal/api/apps_clone.go's own doc
// comment for why).
func (c *Client) CloneApp(ctx context.Context, name, newName string) (AppResource, error) {
	return c.CloneAppWith(ctx, name, CloneAppRequest{NewName: newName})
}

// CloneAppWith is CloneApp with the secret, domain and environment options.
func (c *Client) CloneAppWith(ctx context.Context, name string, req CloneAppRequest) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/clone", req, &out)
	return out, err
}

// ClonePreview is GET /api/v1/apps/{name}/clone/preview's body.
type ClonePreview struct {
	Source      string   `json:"source"`
	WillCopy    []string `json:"will_copy"`
	WillNotCopy []string `json:"will_not_copy"`
	SecretNames []string `json:"secret_names"`
	DataVolumes []string `json:"data_volumes"`
	Domains     []string `json:"source_domains"`
}

// PreviewClone calls GET /api/v1/apps/{name}/clone/preview.
func (c *Client) PreviewClone(ctx context.Context, name string) (ClonePreview, error) {
	var out ClonePreview
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/clone/preview", nil, &out)
	return out, err
}

// ListAppImages calls GET /api/v1/apps/{name}/images: every
// locally-present tag under name's current image's repo, newest first.
func (c *Client) ListAppImages(ctx context.Context, name string) ([]ImageResource, error) {
	var out []ImageResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/images", nil, &out)
	return out, err
}

// TriggerBuild calls POST /api/v1/apps/{name}/builds.
func (c *Client) TriggerBuild(ctx context.Context, name string, req BuildTriggerRequest) (BuildTriggerResponse, error) {
	var out BuildTriggerResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/builds", req, &out)
	return out, err
}

// DeployApp calls POST /api/v1/apps/{name}/deploys: points the app's
// desired image at image. Asynchronous: this returns as soon as the
// desired state is saved, not once a container is actually running it.
// Also how a rollback is done: deploying an older, already-known tag
// with this same method.
//
// confirm must be true just to have the request accepted at all when the
// app is tagged with a protected environment (internal/api/
// environments.go's checkEnvironmentProtection); otherwise the call
// fails with a 409, ignored when the app has no protected environment.
// Even with confirm: true, a protected environment does not deploy
// immediately: the result's PendingApproval is set instead of App, and a
// different, sufficiently privileged user must approve it
// (ApproveDeployApproval below) before this tag actually reaches a
// running container.
func (c *Client) DeployApp(ctx context.Context, name, image string, confirm bool) (DeployTriggerResult, error) {
	return c.DeployAppWith(ctx, name, DeployTriggerRequest{Image: image, Confirm: confirm})
}

// DeployAppWith is DeployApp with the full request: pull and freeze override.
func (c *Client) DeployAppWith(ctx context.Context, name string, req DeployTriggerRequest) (DeployTriggerResult, error) {
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/deploys", req, &out)
	return out, err
}

// GetDeployFreeze calls GET /api/v1/apps/{name}/deploy-freeze.
func (c *Client) GetDeployFreeze(ctx context.Context, name string) (DeployFreezeResource, error) {
	var out DeployFreezeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploy-freeze", nil, &out)
	return out, err
}

// SetDeployFreeze calls PUT /api/v1/apps/{name}/deploy-freeze, replacing the
// app's windows; an empty list clears them.
func (c *Client) SetDeployFreeze(ctx context.Context, name string, windows []FreezeWindowResource) (DeployFreezeResource, error) {
	var out DeployFreezeResource
	if windows == nil {
		windows = []FreezeWindowResource{}
	}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/deploy-freeze", PutDeployFreezeRequest{Windows: windows}, &out)
	return out, err
}

// GetGlobalDeployFreeze calls GET /api/v1/settings/deploy-freeze.
func (c *Client) GetGlobalDeployFreeze(ctx context.Context) (DeployFreezeResource, error) {
	var out DeployFreezeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/deploy-freeze", nil, &out)
	return out, err
}

// VacationFreezeResource is the one-off vacation freeze state.
type VacationFreezeResource struct {
	Active   bool       `json:"active"`
	Until    *time.Time `json:"until,omitempty"`
	DaysLeft int        `json:"days_left"`
	Reason   string     `json:"reason,omitempty"`
}

// GetVacationFreeze calls GET /api/v1/settings/vacation-freeze.
func (c *Client) GetVacationFreeze(ctx context.Context) (VacationFreezeResource, error) {
	var out VacationFreezeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/vacation-freeze", nil, &out)
	return out, err
}

// SetVacationFreeze calls PUT /api/v1/settings/vacation-freeze.
func (c *Client) SetVacationFreeze(ctx context.Context, days int, reason string) (VacationFreezeResource, error) {
	var out VacationFreezeResource
	body := struct {
		Days   int    `json:"days"`
		Reason string `json:"reason,omitempty"`
	}{days, reason}
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/vacation-freeze", body, &out)
	return out, err
}

// ClearVacationFreeze calls DELETE /api/v1/settings/vacation-freeze.
func (c *Client) ClearVacationFreeze(ctx context.Context) (VacationFreezeResource, error) {
	var out VacationFreezeResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/vacation-freeze", nil, &out)
	return out, err
}

// SetGlobalDeployFreeze calls PUT /api/v1/settings/deploy-freeze, replacing
// the fleet-wide windows; an empty list clears them.
func (c *Client) SetGlobalDeployFreeze(ctx context.Context, windows []FreezeWindowResource) (DeployFreezeResource, error) {
	var out DeployFreezeResource
	if windows == nil {
		windows = []FreezeWindowResource{}
	}
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/deploy-freeze", PutDeployFreezeRequest{Windows: windows}, &out)
	return out, err
}

// ListDeployApprovals calls GET /api/v1/deploy-approvals: status
// defaults server-side to "pending" when empty; pass "all" to include
// decided requests too. service filters to one app, empty means every
// app.
func (c *Client) ListDeployApprovals(ctx context.Context, status, service string) ([]DeployApprovalResource, error) {
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	if service != "" {
		q.Set("service", service)
	}
	path := "/api/v1/deploy-approvals"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out DeployApprovalListResult
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Approvals, err
}

// GetDeployApproval calls GET /api/v1/deploy-approvals/{id}.
func (c *Client) GetDeployApproval(ctx context.Context, id string) (DeployApprovalResource, error) {
	var out DeployApprovalResource
	err := c.do(ctx, http.MethodGet, "/api/v1/deploy-approvals/"+PathEscape(id), nil, &out)
	return out, err
}

// ApproveDeployApproval calls POST /api/v1/deploy-approvals/{id}/approve:
// applies the gated deploy/promote through the normal reconcile path.
// Fails with 403 if the caller is the same actor who requested it, or
// 409 if it's no longer pending (already decided, or expired).
func (c *Client) ApproveDeployApproval(ctx context.Context, id string) (DeployApprovalDecisionResult, error) {
	return c.ApproveDeployApprovalWithProof(ctx, id, nil)
}

// ApproveDeployApprovalWithProof is ApproveDeployApproval with an optional step-up proof.
func (c *Client) ApproveDeployApprovalWithProof(ctx context.Context, id string, proof *StepUpProof) (DeployApprovalDecisionResult, error) {
	return c.ApproveDeployApprovalWithState(ctx, id, "", proof)
}

// ApproveDeployApprovalWithState also names the state the approver read, which a held agent action requires.
func (c *Client) ApproveDeployApprovalWithState(ctx context.Context, id, stateDigest string, proof *StepUpProof) (DeployApprovalDecisionResult, error) {
	var out DeployApprovalDecisionResult
	var body any
	if proof != nil || stateDigest != "" {
		body = ApproveDeployApprovalRequest{StepUp: proof, StateDigest: stateDigest}
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-approvals/"+PathEscape(id)+"/approve", body, &out)
	return out, err
}

// RejectDeployApproval calls POST /api/v1/deploy-approvals/{id}/reject:
// records the decision, the app's desired state is left untouched.
func (c *Client) RejectDeployApproval(ctx context.Context, id, reason string) (DeployApprovalResource, error) {
	return c.RejectDeployApprovalWithProof(ctx, id, reason, nil)
}

// RejectDeployApprovalWithProof is RejectDeployApproval with an optional step-up proof.
func (c *Client) RejectDeployApprovalWithProof(ctx context.Context, id, reason string, proof *StepUpProof) (DeployApprovalResource, error) {
	var out DeployApprovalResource
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-approvals/"+PathEscape(id)+"/reject", RejectDeployApprovalRequest{Reason: reason, StepUp: proof}, &out)
	return out, err
}

// SetAppDatabaseAttachment calls PUT /api/v1/apps/{name}/database:
// attaches an existing managed database to name as a real, persisted
// connection env var source.
func (c *Client) SetAppDatabaseAttachment(ctx context.Context, name string, req SetAppDatabaseRequest) (AppDatabaseResource, error) {
	var out AppDatabaseResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/database", req, &out)
	return out, err
}

// ClearAppDatabaseAttachment calls DELETE /api/v1/apps/{name}/database.
func (c *Client) ClearAppDatabaseAttachment(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/database", nil, nil)
}

// CreateAppConnection calls POST /api/v1/apps/{name}/connections: adds
// (or replaces) one entry in name's DatabaseEnv map, the multi-
// connection sibling of SetAppDatabaseAttachment above.
func (c *Client) CreateAppConnection(ctx context.Context, name string, req CreateAppConnectionRequest) (AppConnectionResource, error) {
	var out AppConnectionResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/connections", req, &out)
	return out, err
}

// DeleteAppConnection calls DELETE /api/v1/apps/{name}/connections/{env_var}.
func (c *Client) DeleteAppConnection(ctx context.Context, name, envVar string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/connections/"+PathEscape(envVar), nil, nil)
}

// AppConnectionCheck is the verdict of logging in to a database from an app's network.
type AppConnectionCheck struct {
	EnvVar    string `json:"env_var"`
	Database  string `json:"database_name"`
	Result    string `json:"result"`
	Detail    string `json:"detail,omitempty"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	LatencyMs int    `json:"latency_ms"`
}

// CheckAppConnection calls POST /api/v1/apps/{name}/connections/{env_var}/test.
func (c *Client) CheckAppConnection(ctx context.Context, name, envVar string) (AppConnectionCheck, error) {
	var out AppConnectionCheck
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/connections/"+PathEscape(envVar)+"/test", nil, &out)
	return out, err
}

// ListAppConnections calls GET /api/v1/apps/{name}/connections: every
// DatabaseEnv entry, each resolved against its database's real
// placement so the response says whether it's cross-node-capable today.
func (c *Client) ListAppConnections(ctx context.Context, name string) ([]AppConnectionResource, error) {
	var out []AppConnectionResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/connections", nil, &out)
	return out, err
}

// ListConnectableDatabases calls GET
// /api/v1/apps/{name}/connectable-databases: every managed database name
// could connect to, marked with whether it's already connected and
// whether it's on a different node.
func (c *Client) ListConnectableDatabases(ctx context.Context, name string) ([]ConnectableDatabaseResource, error) {
	var out []ConnectableDatabaseResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/connectable-databases", nil, &out)
	return out, err
}

// SetAppVaultEnv calls PUT /api/v1/apps/{name}/vault-env/{key}: declares
// (or replaces) one env var as resolving live from the platform's
// configured external Vault instance, for an app that already exists.
func (c *Client) SetAppVaultEnv(ctx context.Context, name, key string, req AppVaultEnvRef) (AppVaultEnvRef, error) {
	var out AppVaultEnvRef
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/vault-env/"+PathEscape(key), req, &out)
	return out, err
}

// ClearAppVaultEnv calls DELETE /api/v1/apps/{name}/vault-env/{key}.
func (c *Client) ClearAppVaultEnv(ctx context.Context, name, key string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/vault-env/"+PathEscape(key), nil, nil)
}

// GetAppEgressPolicy calls GET /api/v1/apps/{name}/egress-policy: name's
// current outbound network allowlist, unconfigured (Mode/Allow both
// empty) meaning unrestricted egress.
func (c *Client) GetAppEgressPolicy(ctx context.Context, name string) (AppEgressPolicyResource, error) {
	var out AppEgressPolicyResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/egress-policy", nil, &out)
	return out, err
}

// SetAppEgressPolicy calls PUT /api/v1/apps/{name}/egress-policy: sets
// (or replaces) name's outbound network allowlist.
func (c *Client) SetAppEgressPolicy(ctx context.Context, name string, req SetAppEgressPolicyRequest) (AppEgressPolicyResource, error) {
	var out AppEgressPolicyResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/egress-policy", req, &out)
	return out, err
}

// ClearAppEgressPolicy calls DELETE /api/v1/apps/{name}/egress-policy,
// opting name back out to unrestricted egress.
func (c *Client) ClearAppEgressPolicy(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/egress-policy", nil, nil)
}

// ListAppFiles calls GET /api/v1/apps/{name}/files. Secret files come back
// redacted: path and mode only.
func (c *Client) ListAppFiles(ctx context.Context, name string) (AppFilesResource, error) {
	var out AppFilesResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/files", nil, &out)
	return out, err
}

// SetAppFile calls PUT /api/v1/apps/{name}/files, adding or replacing one
// file; apply restarts the app so the change is live now.
func (c *Client) SetAppFile(ctx context.Context, name string, req SetAppFileRequest, apply bool) (AppFilesResource, error) {
	var out AppFilesResource
	suffix := ""
	if apply {
		suffix = "?apply=restart"
	}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/files"+suffix, req, &out)
	return out, err
}

// DeleteAppFile calls DELETE /api/v1/apps/{name}/files?path=.
func (c *Client) DeleteAppFile(ctx context.Context, name, filePath string, apply bool) error {
	q := "?path=" + url.QueryEscape(filePath)
	if apply {
		q += "&apply=restart"
	}
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/files"+q, nil, nil)
}

// SetAppVolumes calls PUT /api/v1/apps/{name}/volumes: attaches (or
// removes) a named Docker volume outside a redeploy, replacing name's
// whole desired volume list with req.Volumes.
func (c *Client) SetAppVolumes(ctx context.Context, name string, req SetAppVolumesRequest) (SetAppVolumesResponse, error) {
	var out SetAppVolumesResponse
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/volumes", req, &out)
	return out, err
}

// CreateTag calls POST /api/v1/tags.
func (c *Client) CreateTag(ctx context.Context, name string) (TagResource, error) {
	var out TagResource
	err := c.do(ctx, http.MethodPost, "/api/v1/tags", CreateTagRequest{Name: name}, &out)
	return out, err
}

// ListTags calls GET /api/v1/tags.
func (c *Client) ListTags(ctx context.Context) ([]TagResource, error) {
	var out []TagResource
	err := c.do(ctx, http.MethodGet, "/api/v1/tags", nil, &out)
	return out, err
}

// RenameTag calls PATCH /api/v1/tags/{id}.
func (c *Client) RenameTag(ctx context.Context, id, name string) (TagResource, error) {
	var out TagResource
	err := c.do(ctx, http.MethodPatch, "/api/v1/tags/"+PathEscape(id), RenameTagRequest{Name: name}, &out)
	return out, err
}

// DeleteTag calls DELETE /api/v1/tags/{id}.
func (c *Client) DeleteTag(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/tags/"+PathEscape(id), nil, nil)
}

// ListAppsByTag calls GET /api/v1/tags/{id}/apps: every app tagged with
// id, the "list resources filtered by tag" primitive.
func (c *Client) ListAppsByTag(ctx context.Context, id string) ([]TagAppResource, error) {
	var out []TagAppResource
	err := c.do(ctx, http.MethodGet, "/api/v1/tags/"+PathEscape(id)+"/apps", nil, &out)
	return out, err
}

// ListAppTags calls GET /api/v1/apps/{name}/tags.
func (c *Client) ListAppTags(ctx context.Context, name string) ([]TagResource, error) {
	var out []TagResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/tags", nil, &out)
	return out, err
}

// AttachAppTag calls POST /api/v1/apps/{name}/tags: attaches tagName,
// creating it first if this is the first time it's been used.
func (c *Client) AttachAppTag(ctx context.Context, name, tagName string) (TagResource, error) {
	var out TagResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/tags", AttachAppTagRequest{Name: tagName}, &out)
	return out, err
}

// DetachAppTag calls DELETE /api/v1/apps/{name}/tags/{id}: id is the
// tag's ID (from ListAppTags or ListTags above), not its name.
func (c *Client) DetachAppTag(ctx context.Context, name, tagID string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/tags/"+PathEscape(tagID), nil, nil)
}

// ListDatabasesByTag calls GET /api/v1/tags/{id}/databases.
func (c *Client) ListDatabasesByTag(ctx context.Context, id string) ([]TagAppResource, error) {
	var out []TagAppResource
	err := c.do(ctx, http.MethodGet, "/api/v1/tags/"+PathEscape(id)+"/databases", nil, &out)
	return out, err
}

// ListDatabaseTags calls GET /api/v1/databases/{name}/tags.
func (c *Client) ListDatabaseTags(ctx context.Context, name string) ([]TagResource, error) {
	var out []TagResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/tags", nil, &out)
	return out, err
}

// AttachDatabaseTag calls POST /api/v1/databases/{name}/tags, creating the tag on first use.
func (c *Client) AttachDatabaseTag(ctx context.Context, name, tagName string) (TagResource, error) {
	var out TagResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/tags", AttachAppTagRequest{Name: tagName}, &out)
	return out, err
}

// DetachDatabaseTag calls DELETE /api/v1/databases/{name}/tags/{id}.
func (c *Client) DetachDatabaseTag(ctx context.Context, name, tagID string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/tags/"+PathEscape(tagID), nil, nil)
}

// SetAppPreviewEnvOverride calls PUT /api/v1/apps/{name}/preview-env/{key}:
// declares (or replaces) one env var's preview-specific value on an app
// that already exists, applied only the next time a preview environment
// is created from it.
func (c *Client) SetAppPreviewEnvOverride(ctx context.Context, name, key, value string) (AppPreviewEnvOverride, error) {
	var out AppPreviewEnvOverride
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/preview-env/"+PathEscape(key), setAppPreviewEnvOverrideRequest{Value: value}, &out)
	return out, err
}

// ClearAppPreviewEnvOverride calls DELETE /api/v1/apps/{name}/preview-env/{key}.
func (c *Client) ClearAppPreviewEnvOverride(ctx context.Context, name, key string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/preview-env/"+PathEscape(key), nil, nil)
}

// SetAppPreviewEnvExclude calls PUT (exclude) or DELETE (include) on
// /api/v1/apps/{name}/preview-env-exclude/{key}.
func (c *Client) SetAppPreviewEnvExclude(ctx context.Context, name, key string, exclude bool) error {
	method := http.MethodDelete
	if exclude {
		method = http.MethodPut
	}
	return c.do(ctx, method, "/api/v1/apps/"+PathEscape(name)+"/preview-env-exclude/"+PathEscape(key), nil, nil)
}

// ListAppBranchEnv calls GET /api/v1/apps/{name}/branch-env: every
// branch-scoped env var override declared for name, across every
// branch pattern.
func (c *Client) ListAppBranchEnv(ctx context.Context, name string) ([]AppBranchEnvOverride, error) {
	var out []AppBranchEnvOverride
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/branch-env", nil, &out)
	return out, err
}

// SetAppBranchEnv calls POST /api/v1/apps/{name}/branch-env: declares
// (or, for the same branchPattern+key, replaces) one env var's value
// for name, applied only when a preview built from a matching branch is
// deployed.
func (c *Client) SetAppBranchEnv(ctx context.Context, name, branchPattern, key, value string, secret bool) (AppBranchEnvOverride, error) {
	var out AppBranchEnvOverride
	req := setAppBranchEnvRequest{BranchPattern: branchPattern, Key: key, Value: value, Secret: secret}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/branch-env", req, &out)
	return out, err
}

// DeleteAppBranchEnv calls DELETE /api/v1/apps/{name}/branch-env/{id}:
// id is the override's own id (from ListAppBranchEnv or SetAppBranchEnv),
// not a branch name or env var key.
func (c *Client) DeleteAppBranchEnv(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/branch-env/"+PathEscape(id), nil, nil)
}

// ListPRPreviewEnv calls GET /api/v1/apps/{name}/previews/{pr}/env.
func (c *Client) ListPRPreviewEnv(ctx context.Context, name string, pr int) ([]PRPreviewEnvOverride, error) {
	var out []PRPreviewEnvOverride
	err := c.do(ctx, http.MethodGet, prPreviewEnvPath(name, pr), nil, &out)
	return out, err
}

// SetPRPreviewEnv calls POST /api/v1/apps/{name}/previews/{pr}/env: declares
// (or replaces) one env var for that pull request's next preview deploy.
func (c *Client) SetPRPreviewEnv(ctx context.Context, name string, pr int, key, value string, secret bool) (PRPreviewEnvOverride, error) {
	var out PRPreviewEnvOverride
	err := c.do(ctx, http.MethodPost, prPreviewEnvPath(name, pr), setPRPreviewEnvRequest{Key: key, Value: value, Secret: secret}, &out)
	return out, err
}

// DeletePRPreviewEnv calls DELETE /api/v1/apps/{name}/previews/{pr}/env/{id}.
func (c *Client) DeletePRPreviewEnv(ctx context.Context, name string, pr int, id string) error {
	return c.do(ctx, http.MethodDelete, prPreviewEnvPath(name, pr)+"/"+PathEscape(id), nil, nil)
}

func prPreviewEnvPath(name string, pr int) string {
	return "/api/v1/apps/" + PathEscape(name) + "/previews/" + strconv.Itoa(pr) + "/env"
}

// DeployCompose posts composeYAML as the raw body with Content-Type text/yaml.
// The handler reads the body verbatim, so it must not be JSON-marshaled the way do() does.
// Content-Type: text/yaml instead of do()'s hardcoded application/json.
func (c *Client) DeployCompose(ctx context.Context, name string, composeYAML []byte) (ComposeDeployResult, error) {
	return c.DeployComposeFromTemplate(ctx, name, composeYAML, "")
}

// DeployComposeFromTemplate is DeployCompose for a catalog template's compose file; templateID lets the server apply the template's recommended memory limit.
func (c *Client) DeployComposeFromTemplate(ctx context.Context, name string, composeYAML []byte, templateID string) (ComposeDeployResult, error) {
	var out ComposeDeployResult
	query := ""
	if templateID != "" {
		query = "?template=" + url.QueryEscape(templateID)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/compose"+query, bytes.NewReader(composeYAML))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "text/yaml")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as do()
	if err != nil {
		TraceRequest(http.MethodPost, req.URL.String(), "", time.Since(start), err)
		return out, fmt.Errorf("request %s %s: %w", http.MethodPost, req.URL.String(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodPost, req.URL.String(), resp.Status, time.Since(start), nil)

	err = decodeResponse(resp, &out)
	return out, err
}

// RestartApp calls POST /api/v1/apps/{name}/restart: force a running
// container to be recreated with no image change (internal/api/apps.go's
// own handleRestartApp). No request body; the response is the app's
// current desired state, unchanged.
func (c *Client) RestartApp(ctx context.Context, name string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/restart", nil, &out)
	return out, err
}

// ResumeApp calls POST /api/v1/apps/{name}/resume and returns how many quarantined containers it released.
func (c *Client) ResumeApp(ctx context.Context, name string) (int, error) {
	var out struct {
		Resumed int `json:"resumed"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/resume", nil, &out)
	return out.Resumed, err
}

// AppActionQueued calls POST /api/v1/apps/{name}/{action} (restart, start or
// stop) with queue_while_offline set, so an offline node records it as pending.
func (c *Client) AppActionQueued(ctx context.Context, name, action string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/"+action+"?queue_while_offline=true", nil, &out)
	return out, err
}

// StopApp calls POST /api/v1/apps/{name}/stop: marks the service
// suspended, so the reconciler stops (and leaves stopped) its container
// on the next pass, without touching desired state otherwise.
func (c *Client) StopApp(ctx context.Context, name string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/stop", nil, &out)
	return out, err
}

// StartApp calls POST /api/v1/apps/{name}/start: clears the suspended
// flag StopApp set, letting the reconciler bring the container back.
func (c *Client) StartApp(ctx context.Context, name string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/start", nil, &out)
	return out, err
}

// StartAppReleasing is StartApp that also releases the saved changes without approval. It needs root and the plan
// GetPendingChanges returned.
func (c *Client) StartAppReleasing(ctx context.Context, name, plan string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/start?release_changes="+url.QueryEscape(plan), nil, &out)
	return out, err
}

// DeleteApp calls DELETE /api/v1/apps/{name}: removes the app's desired
// state (internal/api/apps.go's own handleDeleteApp doc comment covers
// the known gap that this does not itself stop the running container).
func (c *Client) DeleteApp(ctx context.Context, name string) error {
	_, err := c.DeleteAppResult(ctx, name)
	return err
}

// DeleteAppResult is DELETE /api/v1/apps/{name}'s outcome: Pending is true
// when the app is deleted but its containers are not yet confirmed gone.
type DeleteAppResult struct {
	Pending bool   `json:"pending"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
	// WillNotRestore names credential categories an undo cannot bring back.
	WillNotRestore []string `json:"will_not_restore,omitempty"`
	// VolumesKept names the data a delete_data delete could not remove.
	VolumesKept []KeptVolume `json:"volumes_kept,omitempty"`
}

// KeptVolume mirrors internal/api's keptVolume.
type KeptVolume struct {
	Name     string `json:"name"`
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	Reason   string `json:"reason"`
}

type pendingApproval struct {
	ID string `json:"id"`
}

// parkedDelete is the error for a delete that waits for approval, so no caller reports it as done.
func parkedDelete(name, approvalID string) error {
	return &APIError{StatusCode: http.StatusAccepted, Code: CodeHeldForApproval, Message: fmt.Sprintf(
		"nothing deleted yet: deleting app %q waits for approval %s; approve it with: deploy-approvals approve %s", name, approvalID, approvalID)}
}

// DeleteAppResult calls DELETE /api/v1/apps/{name} and reports whether
// container teardown is still pending (HTTP 202). A parked delete is an error.
func (c *Client) DeleteAppResult(ctx context.Context, name string) (DeleteAppResult, error) {
	var body struct {
		Status  string `json:"status"`
		Message string `json:"message"`
		Error   string `json:"error"`

		WillNotRestore  []string         `json:"will_not_restore"`
		PendingApproval *pendingApproval `json:"pending_approval"`
	}
	if err := c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name), nil, &body); err != nil {
		return DeleteAppResult{}, err
	}
	if body.PendingApproval != nil {
		return DeleteAppResult{}, parkedDelete(name, body.PendingApproval.ID)
	}
	return DeleteAppResult{Pending: body.Status == "teardown_pending", Message: body.Message, Error: body.Error, WillNotRestore: body.WillNotRestore}, nil
}

// GetDeployStatus calls GET /api/v1/apps/{name}/deploys: the application
// controller's current stored reconcile conditions, not a deploy history
// log (internal/api/deploys.go's own handleDeployHistory doc comment).
func (c *Client) GetDeployStatus(ctx context.Context, name string) ([]ConditionResource, error) {
	var out []ConditionResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploys", nil, &out)
	return out, err
}

// GetAppStatus calls GET /api/v1/apps/{name}/status: the same conditions as
// GetDeployStatus plus the server's outcome for the newest deploy. Servers
// without the route answer 404 and callers fall back to GetDeployStatus.
func (c *Client) GetAppStatus(ctx context.Context, name string) (AppStatus, error) {
	var out AppStatus
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/status", nil, &out)
	return out, err
}

// DiagnoseApp calls GET /api/v1/apps/{name}/diagnose
// (internal/api/diagnose.go's handleDiagnoseApp): a read-only,
// deterministic explanation of the app's newest deploy failure or
// crashloop state. deployID pins the diagnosis to one past attempt
// (?deploy_id=); empty means "the app's newest attempt."
func (c *Client) DiagnoseApp(ctx context.Context, name, deployID string) (DiagnosisResource, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/diagnose"
	if deployID != "" {
		path += "?deploy_id=" + url.QueryEscape(deployID)
	}
	var out DiagnosisResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// StuckAction is one typed next step in a StuckReport cause.
type StuckAction struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	FixID string `json:"fix_id,omitempty"`
	Href  string `json:"href,omitempty"`
}

// StuckCause is one ranked likely reason a resource is not ready.
type StuckCause struct {
	Code        string        `json:"code"`
	Title       string        `json:"title"`
	Explanation string        `json:"explanation"`
	Confidence  string        `json:"confidence"`
	Evidence    []string      `json:"evidence"`
	Actions     []StuckAction `json:"actions"`
}

// StuckCondition is one entry of the condition timeline.
type StuckCondition struct {
	Type    string    `json:"type"`
	Status  string    `json:"status"`
	Reason  string    `json:"reason"`
	Message string    `json:"message,omitempty"`
	Since   time.Time `json:"since"`
}

// StuckReport is GET /api/v1/diagnose/{kind}/{name}.
type StuckReport struct {
	Kind            string           `json:"kind"`
	Name            string           `json:"name"`
	Ready           bool             `json:"ready"`
	Stuck           bool             `json:"stuck"`
	NotReadySeconds int64            `json:"not_ready_seconds"`
	ThresholdSecs   int64            `json:"threshold_seconds"`
	Timeline        []StuckCondition `json:"timeline"`
	Causes          []StuckCause     `json:"causes"`
}

// DiagnoseStuck calls GET /api/v1/diagnose/{kind}/{name}.
func (c *Client) DiagnoseStuck(ctx context.Context, kind, name string) (StuckReport, error) {
	var out StuckReport
	err := c.do(ctx, http.MethodGet, "/api/v1/diagnose/"+PathEscape(kind)+"/"+PathEscape(name), nil, &out)
	return out, err
}

// GetAppResourceRecommendation calls GET
// /api/v1/apps/{name}/resource-recommendation
// (internal/api/resource_recommendation.go's handleAppResourceRecommendation):
// a read-only, deterministic memory/CPU right-sizing suggestion derived
// from the app's own historical usage.
func (c *Client) GetAppResourceRecommendation(ctx context.Context, name string) (ResourceRecommendationResource, error) {
	var out ResourceRecommendationResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/resource-recommendation", nil, &out)
	return out, err
}

// GetDatabaseResourceRecommendation calls GET
// /api/v1/databases/{name}/resource-recommendation
// (internal/api/database_resource_recommendation.go's
// handleDatabaseResourceRecommendation): the database-kind counterpart to
// GetAppResourceRecommendation, same wire shape.
func (c *Client) GetDatabaseResourceRecommendation(ctx context.Context, name string) (ResourceRecommendationResource, error) {
	var out ResourceRecommendationResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/resource-recommendation", nil, &out)
	return out, err
}

// GetAppCostEstimate calls GET /api/v1/apps/{name}/cost-estimate
// (internal/api/cost_estimate.go's handleAppCostEstimate): a read-only,
// deterministic "what this would cost elsewhere" estimate derived from
// the app's declared or observed CPU/memory. Not a real bill.
func (c *Client) GetAppCostEstimate(ctx context.Context, name string) (CostEstimateResource, error) {
	var out CostEstimateResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/cost-estimate", nil, &out)
	return out, err
}

// GetAppNetwork calls GET /api/v1/apps/{name}/network
// (internal/api/network.go's handleGetAppNetwork).
func (c *Client) GetAppNetwork(ctx context.Context, name string) (NetworkResource, error) {
	var out NetworkResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/network", nil, &out)
	return out, err
}

// QueryLogs calls GET /api/v1/apps/{name}/logs?from=&to=&q=
// (internal/api/logs.go's handleQueryLogs): a real, historical full-text
// search over already-stored log entries. from/to are sent as RFC3339,
// the same format the server requires (internal/api's parseTimeRange);
// q empty means every entry in the window, matching the server's own
// "empty query" contract.
func (c *Client) QueryLogs(ctx context.Context, name string, from, to time.Time, q string) ([]LogEntryResource, error) {
	return c.QueryLogsCollapsed(ctx, name, from, to, q, false)
}

// QueryLogsCollapsed is QueryLogs with the server-side read-time collapse of
// repeated lines (collapse=1) when collapse is true.
func (c *Client) QueryLogsCollapsed(ctx context.Context, name string, from, to time.Time, q string, collapse bool) ([]LogEntryResource, error) {
	return c.QueryAppLogs(ctx, name, AppLogQuery{From: from, To: to, Text: q, Collapse: collapse})
}

// AppLogQuery narrows a stored-log search; Level is a minimum level name.
type AppLogQuery struct {
	From, To time.Time
	Text     string
	Level    string
	Collapse bool
}

// QueryAppLogs calls GET /api/v1/apps/{name}/logs with every filter q sets.
func (c *Client) QueryAppLogs(ctx context.Context, name string, q AppLogQuery) ([]LogEntryResource, error) {
	query := url.Values{}
	if q.Collapse {
		query.Set("collapse", "1")
	}
	query.Set("from", q.From.UTC().Format(time.RFC3339))
	query.Set("to", q.To.UTC().Format(time.RFC3339))
	if q.Text != "" {
		query.Set("q", q.Text)
	}
	if q.Level != "" {
		query.Set("level", q.Level)
	}
	var out logsResponse
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/logs?"+query.Encode(), nil, &out)
	return out.Entries, err
}

// QueryDatabaseLogs calls GET /api/v1/databases/{name}/logs?from=&to=&q=
// (internal/api/database_logs.go's handleQueryDatabaseLogs), the database
// counterpart to QueryLogs above: same request/response shape, same
// shared queryResourceLogs implementation server-side.
func (c *Client) QueryDatabaseLogs(ctx context.Context, name string, from, to time.Time, q string) ([]LogEntryResource, error) {
	query := url.Values{}
	query.Set("from", from.UTC().Format(time.RFC3339))
	query.Set("to", to.UTC().Format(time.RFC3339))
	if q != "" {
		query.Set("q", q)
	}
	var out logsResponse
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/logs?"+query.Encode(), nil, &out)
	return out.Entries, err
}

// QueryDatabaseSlowQueries calls GET
// /api/v1/databases/{name}/slow-queries?from=&to=&limit=&offset=
// (internal/api/database_slow_queries.go's handleQueryDatabaseSlowQueries),
// returning parsed slow-query entries sorted by duration descending plus
// the total count before limit/offset truncation. limit <= 0 omits the
// ?limit param, letting the server apply its own default.
func (c *Client) QueryDatabaseSlowQueries(ctx context.Context, name string, from, to time.Time, limit, offset int) ([]SlowQueryEntryResource, int, error) {
	var out slowQueriesResponse
	err := c.do(ctx, http.MethodGet, slowQueriesPath(name, from, to, limit, offset, false), nil, &out)
	return out.Entries, out.Total, err
}

// QueryDatabaseSlowQueryGroups is QueryDatabaseSlowQueries with group=true: one
// row per statement shape, largest total time first, and the number of shapes.
func (c *Client) QueryDatabaseSlowQueryGroups(ctx context.Context, name string, from, to time.Time, limit, offset int) ([]SlowQueryGroup, int, error) {
	var out slowQueryGroupsResponse
	err := c.do(ctx, http.MethodGet, slowQueriesPath(name, from, to, limit, offset, true), nil, &out)
	return out.Groups, out.Total, err
}

func slowQueriesPath(name string, from, to time.Time, limit, offset int, group bool) string {
	query := url.Values{}
	query.Set("from", from.UTC().Format(time.RFC3339))
	query.Set("to", to.UTC().Format(time.RFC3339))
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		query.Set("offset", strconv.Itoa(offset))
	}
	if group {
		query.Set("group", "true")
	}
	return "/api/v1/databases/" + PathEscape(name) + "/slow-queries?" + query.Encode()
}

// CreateDatabase calls POST /api/v1/databases.
func (c *Client) CreateDatabase(ctx context.Context, req DatabaseResource) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases", req, &out)
	return out, err
}

// GetDatabase calls GET /api/v1/databases/{name}.
func (c *Client) GetDatabase(ctx context.Context, name string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name), nil, &out)
	return out, err
}

// ListDatabases calls GET /api/v1/databases.
func (c *Client) ListDatabases(ctx context.Context) ([]DatabaseResource, error) {
	var out []DatabaseResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases", nil, &out)
	return out, err
}

// StopDatabase calls POST /api/v1/databases/{name}/stop: marks the
// database suspended, so the reconciler removes its container on the
// next pass without touching desired state or its data volume
// otherwise.
func (c *Client) StopDatabase(ctx context.Context, name string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/stop", nil, &out)
	return out, err
}

// StartDatabase calls POST /api/v1/databases/{name}/start: clears the
// suspended flag StopDatabase set, letting the reconciler bring the
// container back against the same data volume.
func (c *Client) StartDatabase(ctx context.Context, name string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/start", nil, &out)
	return out, err
}

// RestartDatabase calls POST /api/v1/databases/{name}/restart: the container
// is removed before the call returns and rebuilt on the same data.
func (c *Client) RestartDatabase(ctx context.Context, name string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restart", nil, &out)
	return out, err
}

// DeleteDatabase calls DELETE /api/v1/databases/{name}.
func (c *Client) DeleteDatabase(ctx context.Context, name string, force bool) error {
	_, err := c.DeleteDatabaseDetaching(ctx, name, force)
	return err
}

// DatabaseDetach is what a forced delete did to the apps using the database.
type DatabaseDetach struct {
	Apps []string
	// Failed is the number of apps not detached, "unknown", or empty.
	Failed string
}

// DeleteDatabaseDetaching is DeleteDatabase that also returns what a forced delete detached.
func (c *Client) DeleteDatabaseDetaching(ctx context.Context, name string, force bool) (DatabaseDetach, error) {
	path := "/api/v1/databases/" + PathEscape(name)
	if force {
		path += "?force=true"
	}
	h, err := c.doHeaders(ctx, http.MethodDelete, path, nil, nil)
	return databaseDetach(h), err
}

func databaseDetach(h http.Header) DatabaseDetach {
	d := DatabaseDetach{Failed: h.Get("X-Detach-Failed")}
	if v := h.Get("X-Detached-Apps"); v != "" {
		d.Apps = strings.Split(v, ",")
	}
	return d
}

// ListDatabaseEngines calls GET /api/v1/database-engines: every engine
// this control plane can actually create, backing the creation wizard's
// engine picker instead of a hardcoded list.
func (c *Client) ListDatabaseEngines(ctx context.Context) ([]DatabaseEngineResource, error) {
	var out []DatabaseEngineResource
	err := c.do(ctx, http.MethodGet, "/api/v1/database-engines", nil, &out)
	return out, err
}

// SetDatabaseResources calls PUT /api/v1/databases/{name}/resources:
// applies memory/CPU limits to name, replacing whatever was set before.
func (c *Client) SetDatabaseResources(ctx context.Context, name string, resources *ServiceResources) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/resources", SetDatabaseResourcesRequest{Resources: resources}, &out)
	return out, err
}

// SetDatabaseVersionWith calls PUT /api/v1/databases/{name}/version: a minor or patch image change
// over the same data volume. dropIncompatibleParams removes engine parameters the new version refuses.
func (c *Client) SetDatabaseVersionWith(ctx context.Context, name, version string, dropIncompatibleParams bool) (DatabaseResource, error) {
	var out DatabaseResource
	body := map[string]any{"version": version, "drop_incompatible_params": dropIncompatibleParams}
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/version", body, &out)
	return out, err
}

// SetDatabasePublicAccess calls PUT /api/v1/databases/{name}/public-access:
// exposes name on the host at port (0 requests auto-assignment) bound to
// bindAddress ("" requests the server's own default, "private").
func (c *Client) SetDatabasePublicAccess(ctx context.Context, name string, port int, bindAddress string) (DatabasePublicAccessResource, error) {
	var out DatabasePublicAccessResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/public-access", SetDatabasePublicAccessRequest{Port: port, BindAddress: bindAddress}, &out)
	return out, err
}

// ClearDatabasePublicAccess calls DELETE /api/v1/databases/{name}/public-access:
// returns name to internal-network-only, the reverse of
// SetDatabasePublicAccess.
func (c *Client) ClearDatabasePublicAccess(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/public-access", nil, nil)
}

// ExecApp calls POST /api/v1/apps/{name}/exec: runs command (plus args)
// inside the app's currently running container and returns its
// stdout/stderr/exit code once it finishes. AbilityRoot-gated
// server-side (internal/api/exec.go's own doc comment: secrets are
// injected as plaintext env vars, so exec can read them anyway, and
// must sit behind the tier that boundary implies).
func (c *Client) ExecApp(ctx context.Context, name string, req ExecRequest) (ExecResponse, error) {
	var out ExecResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/exec", req, &out)
	return out, err
}

// ListDomains calls GET /api/v1/domains: every service_domains row
// across every app, aggregated in one call.
func (c *Client) ListDomains(ctx context.Context) ([]DomainResource, error) {
	var out []DomainResource
	err := c.do(ctx, http.MethodGet, "/api/v1/domains", nil, &out)
	return out, err
}

// GetCloudflareDNS calls GET /api/v1/settings/cloudflare-dns: the
// Cloudflare DNS-01 credential's enabled/has_token state, needed for
// ACME to issue real wildcard certificates (HTTP-01 cannot).
func (c *Client) GetCloudflareDNS(ctx context.Context) (CloudflareDNSResource, error) {
	var out CloudflareDNSResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/cloudflare-dns", nil, &out)
	return out, err
}

// SetCloudflareDNS calls PUT /api/v1/settings/cloudflare-dns.
func (c *Client) SetCloudflareDNS(ctx context.Context, req UpdateCloudflareDNSRequest) (CloudflareDNSResource, error) {
	var out CloudflareDNSResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/cloudflare-dns", req, &out)
	return out, err
}

// DisconnectCloudflareDNS calls DELETE /api/v1/settings/cloudflare-dns.
func (c *Client) DisconnectCloudflareDNS(ctx context.Context) (CloudflareDNSResource, error) {
	var out CloudflareDNSResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/cloudflare-dns", nil, &out)
	return out, err
}

// route53DNSSettingsPath is /api/v1/settings/route53-dns, shared by all
// three Route53DNS methods below rather than repeated as a literal.
const route53DNSSettingsPath = "/api/v1/settings/route53-dns"

// GetRoute53DNS calls GET /api/v1/settings/route53-dns: a second,
// independent ACME DNS-01 provider's enabled/credential-presence state,
// mirroring GetCloudflareDNS's own shape.
func (c *Client) GetRoute53DNS(ctx context.Context) (Route53DNSResource, error) {
	var out Route53DNSResource
	err := c.do(ctx, http.MethodGet, route53DNSSettingsPath, nil, &out)
	return out, err
}

// SetRoute53DNS calls PUT /api/v1/settings/route53-dns.
func (c *Client) SetRoute53DNS(ctx context.Context, req UpdateRoute53DNSRequest) (Route53DNSResource, error) {
	var out Route53DNSResource
	err := c.do(ctx, http.MethodPut, route53DNSSettingsPath, req, &out)
	return out, err
}

// DisconnectRoute53DNS calls DELETE /api/v1/settings/route53-dns.
func (c *Client) DisconnectRoute53DNS(ctx context.Context) (Route53DNSResource, error) {
	var out Route53DNSResource
	err := c.do(ctx, http.MethodDelete, route53DNSSettingsPath, nil, &out)
	return out, err
}

// GetCloudflareTunnel calls GET /api/v1/settings/cloudflare-tunnel: the
// cloudflared container's configured/observed state, exposing the
// control plane through a Cloudflare Tunnel instead of an inbound port.
func (c *Client) GetCloudflareTunnel(ctx context.Context) (CloudflareTunnelResource, error) {
	var out CloudflareTunnelResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/cloudflare-tunnel", nil, &out)
	return out, err
}

// SetCloudflareTunnel calls PUT /api/v1/settings/cloudflare-tunnel.
func (c *Client) SetCloudflareTunnel(ctx context.Context, req UpdateCloudflareTunnelRequest) (CloudflareTunnelResource, error) {
	var out CloudflareTunnelResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/cloudflare-tunnel", req, &out)
	return out, err
}

// DisconnectCloudflareTunnel calls DELETE
// /api/v1/settings/cloudflare-tunnel: disables the tunnel and clears the
// stored token in one step.
func (c *Client) DisconnectCloudflareTunnel(ctx context.Context) (CloudflareTunnelResource, error) {
	var out CloudflareTunnelResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/cloudflare-tunnel", nil, &out)
	return out, err
}

// CheckCloudflareTunnelHostname calls POST /api/v1/settings/cloudflare-tunnel/check.
func (c *Client) CheckCloudflareTunnelHostname(ctx context.Context, hostname string) (CloudflareTunnelCheck, error) {
	var out CloudflareTunnelCheck
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/cloudflare-tunnel/check", map[string]string{"hostname": hostname}, &out)
	return out, err
}

// GetCloudflareTunnelRoutes calls GET /api/v1/settings/cloudflare-tunnel/routes.
func (c *Client) GetCloudflareTunnelRoutes(ctx context.Context) ([]CloudflareTunnelLoggedRoute, error) {
	var out struct {
		Routes []CloudflareTunnelLoggedRoute `json:"routes"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/cloudflare-tunnel/routes", nil, &out)
	return out.Routes, err
}

// PublishApp calls POST /api/v1/domains/publish; applying needs step-up.
func (c *Client) PublishApp(ctx context.Context, req PublishAppRequest) (PublishApp, error) {
	var out PublishApp
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/publish", req, &out)
	return out, err
}

// UnpublishApp calls POST /api/v1/domains/unpublish.
func (c *Client) UnpublishApp(ctx context.Context, appID, hostname string, dryRun bool) (PublishApp, error) {
	var out PublishApp
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/unpublish", map[string]any{"app_id": appID, "hostname": hostname, "dry_run": dryRun}, &out)
	return out, err
}

// ListPublished calls GET /api/v1/domains/published for one app.
func (c *Client) ListPublished(ctx context.Context, appID string) ([]PublishedHost, error) {
	var out struct {
		Published []PublishedHost `json:"published"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/domains/published?app_id="+url.QueryEscape(appID), nil, &out)
	return out.Published, err
}

// ListLeftoverPublished lists tunnel hostnames that nothing serves any more.
func (c *Client) ListLeftoverPublished(ctx context.Context) ([]PublishedHost, error) {
	var out struct {
		Published []PublishedHost `json:"published"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/domains/published?orphaned=true", nil, &out)
	return out.Published, err
}

// SetDashboardTunnel calls POST /api/v1/settings/dashboard-tunnel; applying needs step-up.
func (c *Client) SetDashboardTunnel(ctx context.Context, req DashboardTunnelRequest) (DashboardTunnel, error) {
	var out DashboardTunnel
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/dashboard-tunnel", req, &out)
	return out, err
}

// GetCloudflareTunnelLogs calls GET /api/v1/settings/cloudflare-tunnel/logs; lines 0 uses the server default.
func (c *Client) GetCloudflareTunnelLogs(ctx context.Context, lines int) (CloudflareTunnelLogsResource, error) {
	var out CloudflareTunnelLogsResource
	path := "/api/v1/settings/cloudflare-tunnel/logs"
	if lines > 0 {
		path += "?lines=" + strconv.Itoa(lines)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetVault calls GET /api/v1/settings/vault: the external Vault
// integration's configured state, for resolving { vault: { path, key } }
// app.yaml env vars.
func (c *Client) GetVault(ctx context.Context) (VaultSettingsResource, error) {
	var out VaultSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/vault", nil, &out)
	return out, err
}

// SetVault calls PUT /api/v1/settings/vault.
func (c *Client) SetVault(ctx context.Context, req UpdateVaultSettingsRequest) (VaultSettingsResource, error) {
	var out VaultSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/vault", req, &out)
	return out, err
}

// DisconnectVault calls DELETE /api/v1/settings/vault: disables vault
// and clears the stored credential in one step.
func (c *Client) DisconnectVault(ctx context.Context) (VaultSettingsResource, error) {
	var out VaultSettingsResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/vault", nil, &out)
	return out, err
}

// GetRegistrySettings calls GET /api/v1/settings/registry: the built-in
// registry container's configured/observed state.
func (c *Client) GetRegistrySettings(ctx context.Context) (RegistrySettingsResource, error) {
	var out RegistrySettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/registry", nil, &out)
	return out, err
}

// UpdateRegistrySettings calls PUT /api/v1/settings/registry.
func (c *Client) UpdateRegistrySettings(ctx context.Context, req UpdateRegistrySettingsRequest) (RegistrySettingsResource, error) {
	var out RegistrySettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/registry", req, &out)
	return out, err
}

// DisableRegistry calls DELETE /api/v1/settings/registry: disables the
// registry and clears its generated credentials in one step.
func (c *Client) DisableRegistry(ctx context.Context) (RegistrySettingsResource, error) {
	var out RegistrySettingsResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/registry", nil, &out)
	return out, err
}

// ListRegistryRepositories calls GET /api/v1/registry/repositories: every
// repository name pushed to the built-in registry.
func (c *Client) ListRegistryRepositories(ctx context.Context) (RegistryRepositoriesResource, error) {
	var out RegistryRepositoriesResource
	err := c.do(ctx, http.MethodGet, "/api/v1/registry/repositories", nil, &out)
	return out, err
}

// ListRegistryTags calls GET /api/v1/registry/tags?repository=<name>:
// every tag pushed for one repository in the built-in registry.
func (c *Client) ListRegistryTags(ctx context.Context, repository string) (RegistryTagsResource, error) {
	q := url.Values{}
	q.Set("repository", repository)
	var out RegistryTagsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/registry/tags?"+q.Encode(), nil, &out)
	return out, err
}

// ListOAuthProviderSettings calls GET /api/v1/settings/oauth: every
// provider's full sign-in configuration.
func (c *Client) ListOAuthProviderSettings(ctx context.Context) ([]OAuthProviderSettingsResource, error) {
	var out []OAuthProviderSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/oauth", nil, &out)
	return out, err
}

// UpdateOAuthProviderSettings calls PUT /api/v1/settings/oauth/{provider}.
func (c *Client) UpdateOAuthProviderSettings(ctx context.Context, provider string, req UpdateOAuthProviderSettingsRequest) (OAuthProviderSettingsResource, error) {
	var out OAuthProviderSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/oauth/"+PathEscape(provider), req, &out)
	return out, err
}

// GetEmailSettings calls GET /api/v1/settings/email.
func (c *Client) GetEmailSettings(ctx context.Context) (EmailSettingsResource, error) {
	var out EmailSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/email", nil, &out)
	return out, err
}

// UpdateEmailSettings calls PUT /api/v1/settings/email.
func (c *Client) UpdateEmailSettings(ctx context.Context, req EmailSettingsResource) (EmailSettingsResource, error) {
	var out EmailSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/email", req, &out)
	return out, err
}

// domainAuthPath builds /api/v1/apps/{name}/domains/{domain}/auth,
// shared by all three domain basic auth methods below.
func domainAuthPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/auth"
}

// GetDomainBasicAuth calls GET /api/v1/apps/{name}/domains/{domain}/auth:
// domain's current HTTP Basic Auth state.
func (c *Client) GetDomainBasicAuth(ctx context.Context, name, domain string) (DomainBasicAuthResource, error) {
	var out DomainBasicAuthResource
	err := c.do(ctx, http.MethodGet, domainAuthPath(name, domain), nil, &out)
	return out, err
}

// SetDomainBasicAuth calls PUT /api/v1/apps/{name}/domains/{domain}/auth:
// enables HTTP Basic Auth on domain, enforced by Caddy on the next
// ingress reconcile pass.
func (c *Client) SetDomainBasicAuth(ctx context.Context, name, domain string, req SetDomainBasicAuthRequest) (DomainBasicAuthResource, error) {
	var out DomainBasicAuthResource
	err := c.do(ctx, http.MethodPut, domainAuthPath(name, domain), req, &out)
	return out, err
}

// ClearDomainBasicAuth calls DELETE
// /api/v1/apps/{name}/domains/{domain}/auth: removes basic auth
// protection from domain.
func (c *Client) ClearDomainBasicAuth(ctx context.Context, name, domain string) (DomainBasicAuthResource, error) {
	var out DomainBasicAuthResource
	err := c.do(ctx, http.MethodDelete, domainAuthPath(name, domain), nil, &out)
	return out, err
}

// domainMaintenancePath builds
// /api/v1/apps/{name}/domains/{domain}/maintenance, shared by all three
// domain maintenance methods below, mirroring domainAuthPath's identical
// shape for a different per-domain toggle.
func domainMaintenancePath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/maintenance"
}

// GetDomainMaintenance calls GET
// /api/v1/apps/{name}/domains/{domain}/maintenance: domain's current
// maintenance-mode state.
func (c *Client) GetDomainMaintenance(ctx context.Context, name, domain string) (DomainMaintenanceResource, error) {
	var out DomainMaintenanceResource
	err := c.do(ctx, http.MethodGet, domainMaintenancePath(name, domain), nil, &out)
	return out, err
}

// SetDomainMaintenance calls PUT
// /api/v1/apps/{name}/domains/{domain}/maintenance: enables maintenance
// mode on domain, enforced by Caddy on the next ingress reconcile pass.
func (c *Client) SetDomainMaintenance(ctx context.Context, name, domain string) (DomainMaintenanceResource, error) {
	var out DomainMaintenanceResource
	err := c.do(ctx, http.MethodPut, domainMaintenancePath(name, domain), nil, &out)
	return out, err
}

// SetDomainMaintenanceOptions calls PUT
// /api/v1/apps/{name}/domains/{domain}/maintenance with page copy, an end
// time and bypass rules.
func (c *Client) SetDomainMaintenanceOptions(ctx context.Context, name, domain string, req SetDomainMaintenanceRequest) (DomainMaintenanceResource, error) {
	var out DomainMaintenanceResource
	err := c.do(ctx, http.MethodPut, domainMaintenancePath(name, domain), req, &out)
	return out, err
}

// ClearDomainMaintenance calls DELETE
// /api/v1/apps/{name}/domains/{domain}/maintenance: disables
// maintenance mode on domain.
func (c *Client) ClearDomainMaintenance(ctx context.Context, name, domain string) (DomainMaintenanceResource, error) {
	var out DomainMaintenanceResource
	err := c.do(ctx, http.MethodDelete, domainMaintenancePath(name, domain), nil, &out)
	return out, err
}

func appMaintenancePath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/maintenance"
}

// GetAppMaintenance calls GET /api/v1/apps/{name}/maintenance: the state of every domain of the app.
func (c *Client) GetAppMaintenance(ctx context.Context, name string) (AppMaintenanceResource, error) {
	var out AppMaintenanceResource
	err := c.do(ctx, http.MethodGet, appMaintenancePath(name), nil, &out)
	return out, err
}

// SetAppMaintenance calls PUT /api/v1/apps/{name}/maintenance: maintenance on every domain, all or none.
func (c *Client) SetAppMaintenance(ctx context.Context, name string, req SetDomainMaintenanceRequest) (AppMaintenanceResource, error) {
	var out AppMaintenanceResource
	err := c.do(ctx, http.MethodPut, appMaintenancePath(name), req, &out)
	return out, err
}

// ClearAppMaintenance calls DELETE /api/v1/apps/{name}/maintenance: ends maintenance on every domain.
func (c *Client) ClearAppMaintenance(ctx context.Context, name string) (AppMaintenanceResource, error) {
	var out AppMaintenanceResource
	err := c.do(ctx, http.MethodDelete, appMaintenancePath(name), nil, &out)
	return out, err
}

// domainTLSCertPath builds
// /api/v1/apps/{name}/domains/{domain}/tls-cert, shared by all three
// domain BYO TLS certificate methods below, mirroring domainAuthPath's
// identical shape for a different per-domain toggle.
func domainTLSCertPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/tls-cert"
}

// GetDomainTLSCert calls GET /api/v1/apps/{name}/domains/{domain}/tls-cert:
// domain's current BYO certificate state.
func (c *Client) GetDomainTLSCert(ctx context.Context, name, domain string) (DomainTLSCertResource, error) {
	var out DomainTLSCertResource
	err := c.do(ctx, http.MethodGet, domainTLSCertPath(name, domain), nil, &out)
	return out, err
}

// SetDomainTLSCert calls PUT
// /api/v1/apps/{name}/domains/{domain}/tls-cert: uploads a BYO
// certificate for domain, used by Caddy in place of automatic ACME/
// internal issuance on the next ingress reconcile pass.
func (c *Client) SetDomainTLSCert(ctx context.Context, name, domain string, req SetDomainTLSCertRequest) (DomainTLSCertResource, error) {
	var out DomainTLSCertResource
	err := c.do(ctx, http.MethodPut, domainTLSCertPath(name, domain), req, &out)
	return out, err
}

// ClearDomainTLSCert calls DELETE
// /api/v1/apps/{name}/domains/{domain}/tls-cert: removes domain's BYO
// certificate, reverting it to automatic ACME/internal issuance.
func (c *Client) ClearDomainTLSCert(ctx context.Context, name, domain string) (DomainTLSCertResource, error) {
	var out DomainTLSCertResource
	err := c.do(ctx, http.MethodDelete, domainTLSCertPath(name, domain), nil, &out)
	return out, err
}

// RenewDomainCertificate calls POST
// /api/v1/apps/{name}/domains/{domain}/cert/renew: forces re-issuance of
// domain's automatically-managed certificate (ACME or internal; not valid
// for a domain with a BYO certificate uploaded, see
// handleRenewDomainCertificate's own doc comment).
func (c *Client) RenewDomainCertificate(ctx context.Context, name, domain, reason string) (RenewCertificateResource, error) {
	var out RenewCertificateResource
	var body any
	if reason != "" {
		body = map[string]string{"reason": reason}
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/domains/"+PathEscape(domain)+"/cert/renew", body, &out)
	return out, err
}

// domainWAFPath builds /api/v1/apps/{name}/domains/{domain}/waf, shared
// by all three domain WAF/rate-limit methods below, mirroring
// domainAuthPath's identical shape for a different per-domain toggle.
func domainWAFPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/waf"
}

// GetDomainWAF calls GET /api/v1/apps/{name}/domains/{domain}/waf:
// domain's current WAF and rate-limit state.
func (c *Client) GetDomainWAF(ctx context.Context, name, domain string) (DomainWAFResource, error) {
	var out DomainWAFResource
	err := c.do(ctx, http.MethodGet, domainWAFPath(name, domain), nil, &out)
	return out, err
}

// SetDomainWAF calls PUT /api/v1/apps/{name}/domains/{domain}/waf: sets
// WAF and/or rate-limit configuration for domain, enforced by Caddy on
// the next ingress reconcile pass.
func (c *Client) SetDomainWAF(ctx context.Context, name, domain string, req SetDomainWAFRequest) (DomainWAFResource, error) {
	var out DomainWAFResource
	err := c.do(ctx, http.MethodPut, domainWAFPath(name, domain), req, &out)
	return out, err
}

// ClearDomainWAF calls DELETE /api/v1/apps/{name}/domains/{domain}/waf:
// resets domain to no WAF and no rate limiting.
func (c *Client) ClearDomainWAF(ctx context.Context, name, domain string) (DomainWAFResource, error) {
	var out DomainWAFResource
	err := c.do(ctx, http.MethodDelete, domainWAFPath(name, domain), nil, &out)
	return out, err
}

// AppLoginGateResource mirrors GET/PUT /api/v1/apps/{name}/login-gate.
type AppLoginGateResource struct {
	App              string   `json:"app"`
	Enabled          bool     `json:"enabled"`
	Allow            string   `json:"allow"`
	SetupHold        bool     `json:"setup_hold,omitempty"`
	InheritedFrom    string   `json:"inherited_from,omitempty"`
	Domains          []string `json:"domains"`
	Warnings         []string `json:"warnings"`
	BuiltinAvailable bool     `json:"builtin_available"`
}

// SetAppLoginGateRequest is the PUT body; empty Allow keeps the saved preset.
type SetAppLoginGateRequest struct {
	Enabled bool   `json:"enabled"`
	Allow   string `json:"allow,omitempty"`
}

// GetAppLoginGate calls GET /api/v1/apps/{name}/login-gate.
func (c *Client) GetAppLoginGate(ctx context.Context, name string) (AppLoginGateResource, error) {
	var out AppLoginGateResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/login-gate", nil, &out)
	return out, err
}

// SetAppLoginGate calls PUT /api/v1/apps/{name}/login-gate.
func (c *Client) SetAppLoginGate(ctx context.Context, name string, req SetAppLoginGateRequest) (AppLoginGateResource, error) {
	var out AppLoginGateResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/login-gate", req, &out)
	return out, err
}

// ReleaseSetupHold calls POST /api/v1/apps/{name}/setup-hold/release.
func (c *Client) ReleaseSetupHold(ctx context.Context, name string) (AppLoginGateResource, error) {
	var out AppLoginGateResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/setup-hold/release", nil, &out)
	return out, err
}

// GuestLinkResource mirrors one entry of /api/v1/apps/{name}/guest-links.
type GuestLinkResource struct {
	ID         string     `json:"id"`
	App        string     `json:"app"`
	Label      string     `json:"label"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Status     string     `json:"status"`
}

// CreateGuestLinkRequest is the POST body; ExpiresIn is required.
type CreateGuestLinkRequest struct {
	Label     string `json:"label"`
	ExpiresIn string `json:"expires_in"`
}

// CreatedGuestLink carries the secret URL, returned only once.
type CreatedGuestLink struct {
	GuestLinkResource
	URL string `json:"url"`
}

func guestLinksPath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/guest-links"
}

// ListGuestLinks calls GET /api/v1/apps/{name}/guest-links.
func (c *Client) ListGuestLinks(ctx context.Context, name string) ([]GuestLinkResource, error) {
	var out []GuestLinkResource
	err := c.do(ctx, http.MethodGet, guestLinksPath(name), nil, &out)
	return out, err
}

// CreateGuestLink calls POST /api/v1/apps/{name}/guest-links.
func (c *Client) CreateGuestLink(ctx context.Context, name string, req CreateGuestLinkRequest) (CreatedGuestLink, error) {
	var out CreatedGuestLink
	err := c.do(ctx, http.MethodPost, guestLinksPath(name), req, &out)
	return out, err
}

// RevokeGuestLink calls DELETE /api/v1/apps/{name}/guest-links/{id}.
func (c *Client) RevokeGuestLink(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, guestLinksPath(name)+"/"+PathEscape(id), nil, nil)
}

func previewPath(app string, pr int) string {
	return "/api/v1/apps/" + PathEscape(app) + "/previews/" + strconv.Itoa(pr)
}

// ListPreviewGuestLinks calls GET /api/v1/apps/{name}/previews/{number}/guest-links.
func (c *Client) ListPreviewGuestLinks(ctx context.Context, app string, pr int) ([]GuestLinkResource, error) {
	var out []GuestLinkResource
	err := c.do(ctx, http.MethodGet, previewPath(app, pr)+"/guest-links", nil, &out)
	return out, err
}

// CreatePreviewGuestLink calls POST /api/v1/apps/{name}/previews/{number}/guest-links.
func (c *Client) CreatePreviewGuestLink(ctx context.Context, app string, pr int, req CreateGuestLinkRequest) (CreatedGuestLink, error) {
	var out CreatedGuestLink
	err := c.do(ctx, http.MethodPost, previewPath(app, pr)+"/guest-links", req, &out)
	return out, err
}

// RevokePreviewGuestLink calls DELETE /api/v1/apps/{name}/previews/{number}/guest-links/{id}.
func (c *Client) RevokePreviewGuestLink(ctx context.Context, app string, pr int, id string) error {
	return c.do(ctx, http.MethodDelete, previewPath(app, pr)+"/guest-links/"+PathEscape(id), nil, nil)
}

// PreviewCompareSide is one side of a preview comparison; 0 means unknown or no limit.
type PreviewCompareSide struct {
	App         string `json:"app"`
	CommitSHA   string `json:"commit_sha,omitempty"`
	Image       string `json:"image"`
	ImageBytes  int64  `json:"image_bytes"`
	MemoryBytes int64  `json:"memory_bytes"`
	NanoCPUs    int64  `json:"nano_cpus"`
	Replicas    int    `json:"replicas"`
}

// PreviewCompareVariable names a variable and how each side stores it, never its value.
type PreviewCompareVariable struct {
	Name       string `json:"name"`
	Production string `json:"production,omitempty"`
	Preview    string `json:"preview,omitempty"`
}

// PreviewComparison is one preview next to production.
type PreviewComparison struct {
	Production PreviewCompareSide       `json:"production"`
	Preview    PreviewCompareSide       `json:"preview"`
	Variables  []PreviewCompareVariable `json:"variables"`
}

// ComparePreview calls GET /api/v1/apps/{name}/previews/{number}/compare.
func (c *Client) ComparePreview(ctx context.Context, app string, pr int) (PreviewComparison, error) {
	var out PreviewComparison
	err := c.do(ctx, http.MethodGet, previewPath(app, pr)+"/compare", nil, &out)
	return out, err
}

// ComposeStackListItem is one app deployed from a compose file.
type ComposeStackListItem struct {
	AppID      string `json:"app_id"`
	Phase      string `json:"phase"`
	Revision   int    `json:"revision"`
	Services   int    `json:"services"`
	DeployedAt string `json:"deployed_at,omitempty"`
	TemplateID string `json:"template_id,omitempty"`
}

// ListComposeStacks calls GET /api/v1/compose.
func (c *Client) ListComposeStacks(ctx context.Context) ([]ComposeStackListItem, error) {
	var out struct {
		Stacks []ComposeStackListItem `json:"stacks"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/compose", nil, &out)
	return out.Stacks, err
}

// AuditAnchorHead calls GET /api/v1/audit-log/anchor, the signed chain head.
func (c *Client) AuditAnchorHead(ctx context.Context) (AuditAnchor, error) {
	var out AuditAnchor
	err := c.do(ctx, http.MethodGet, "/api/v1/audit-log/anchor", nil, &out)
	return out, err
}

func domainAuthGatePath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/auth-gate"
}

// GetDomainAuthGate calls GET /api/v1/apps/{name}/domains/{domain}/auth-gate.
func (c *Client) GetDomainAuthGate(ctx context.Context, name, domain string) (DomainAuthGateResource, error) {
	var out DomainAuthGateResource
	err := c.do(ctx, http.MethodGet, domainAuthGatePath(name, domain), nil, &out)
	return out, err
}

// SetDomainAuthGate calls PUT /api/v1/apps/{name}/domains/{domain}/auth-gate.
func (c *Client) SetDomainAuthGate(ctx context.Context, name, domain string, req SetDomainAuthGateRequest) (DomainAuthGateResource, error) {
	var out DomainAuthGateResource
	err := c.do(ctx, http.MethodPut, domainAuthGatePath(name, domain), req, &out)
	return out, err
}

// ClearDomainAuthGate calls DELETE /api/v1/apps/{name}/domains/{domain}/auth-gate.
func (c *Client) ClearDomainAuthGate(ctx context.Context, name, domain string) (DomainAuthGateResource, error) {
	var out DomainAuthGateResource
	err := c.do(ctx, http.MethodDelete, domainAuthGatePath(name, domain), nil, &out)
	return out, err
}

// ListAuthGateEvents calls GET .../auth-gate/events. since is a duration
// such as "24h" or "7d"; empty uses the server default.
func (c *Client) ListAuthGateEvents(ctx context.Context, name, domain, since string) (AuthGateEventsResponse, error) {
	var out AuthGateEventsResponse
	path := domainAuthGatePath(name, domain) + "/events"
	if since != "" {
		path += "?" + url.Values{"since": {since}}.Encode()
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RevokeAuthGateSessions calls DELETE .../auth-gate/sessions.
func (c *Client) RevokeAuthGateSessions(ctx context.Context, name, domain string) (AuthGateSessionsRevoked, error) {
	var out AuthGateSessionsRevoked
	err := c.do(ctx, http.MethodDelete, domainAuthGatePath(name, domain)+"/sessions", nil, &out)
	return out, err
}

// dnsRecordsPath builds /api/v1/apps/{name}/domains/{domain}/dns-records,
// shared by all four DNS record methods below, mirroring domainWAFPath's
// identical shape for a different per-domain resource.
func dnsRecordsPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/dns-records"
}

// ListDNSRecords calls GET /api/v1/apps/{name}/domains/{domain}/dns-records:
// every record in domain's best-effort zone, from whichever ACME DNS-01
// provider is configured, each with a live resolution status.
func (c *Client) ListDNSRecords(ctx context.Context, name, domain string) (DNSRecordsResponse, error) {
	var out DNSRecordsResponse
	err := c.do(ctx, http.MethodGet, dnsRecordsPath(name, domain), nil, &out)
	return out, err
}

// CreateDNSRecord calls POST .../dns-records: appends a new record to
// domain's zone, leaving any existing record with the same name and
// type untouched.
func (c *Client) CreateDNSRecord(ctx context.Context, name, domain string, record DNSRecordResource) (DNSRecordsResponse, error) {
	var out DNSRecordsResponse
	err := c.do(ctx, http.MethodPost, dnsRecordsPath(name, domain), record, &out)
	return out, err
}

// UpdateDNSRecord calls PUT .../dns-records: replaces one exact record
// (req.Original) with a new value (req.Record).
func (c *Client) UpdateDNSRecord(ctx context.Context, name, domain string, req UpdateDNSRecordRequest) (DNSRecordsResponse, error) {
	var out DNSRecordsResponse
	err := c.do(ctx, http.MethodPut, dnsRecordsPath(name, domain), req, &out)
	return out, err
}

// DeleteDNSRecord calls DELETE .../dns-records: removes one exact
// record (name, type, and value must all match). Idempotent.
func (c *Client) DeleteDNSRecord(ctx context.Context, name, domain string, record DNSRecordResource) (DNSRecordsResponse, error) {
	var out DNSRecordsResponse
	err := c.do(ctx, http.MethodDelete, dnsRecordsPath(name, domain), record, &out)
	return out, err
}

// domainRedirectPath builds /api/v1/apps/{name}/domains/{domain}/redirect,
// shared by all three domain redirect methods below, mirroring
// domainWAFPath's identical shape for a different per-domain toggle.
func domainRedirectPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/redirect"
}

// GetDomainRedirect calls GET
// /api/v1/apps/{name}/domains/{domain}/redirect: domain's current
// redirect configuration.
func (c *Client) GetDomainRedirect(ctx context.Context, name, domain string) (DomainRedirectResource, error) {
	var out DomainRedirectResource
	err := c.do(ctx, http.MethodGet, domainRedirectPath(name, domain), nil, &out)
	return out, err
}

// SetDomainRedirect calls PUT
// /api/v1/apps/{name}/domains/{domain}/redirect: configures domain to
// redirect to a target URL, enforced by Caddy on the next ingress
// reconcile pass.
func (c *Client) SetDomainRedirect(ctx context.Context, name, domain string, req SetDomainRedirectRequest) (DomainRedirectResource, error) {
	var out DomainRedirectResource
	err := c.do(ctx, http.MethodPut, domainRedirectPath(name, domain), req, &out)
	return out, err
}

// ClearDomainRedirect calls DELETE
// /api/v1/apps/{name}/domains/{domain}/redirect: removes domain's
// redirect.
func (c *Client) ClearDomainRedirect(ctx context.Context, name, domain string) (DomainRedirectResource, error) {
	var out DomainRedirectResource
	err := c.do(ctx, http.MethodDelete, domainRedirectPath(name, domain), nil, &out)
	return out, err
}

// domainErrorPagesPath builds
// /api/v1/apps/{name}/domains/{domain}/error-pages, shared by every
// domain error-pages method below, mirroring domainWAFPath's identical
// shape for a different per-domain toggle.
func domainErrorPagesPath(name, domain string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/error-pages"
}

// GetDomainErrorPages calls GET
// /api/v1/apps/{name}/domains/{domain}/error-pages: every custom error
// page currently configured for domain.
func (c *Client) GetDomainErrorPages(ctx context.Context, name, domain string) (DomainErrorPagesResource, error) {
	var out DomainErrorPagesResource
	err := c.do(ctx, http.MethodGet, domainErrorPagesPath(name, domain), nil, &out)
	return out, err
}

// SetDomainErrorPage calls PUT
// /api/v1/apps/{name}/domains/{domain}/error-pages: upserts one
// status-code-to-body mapping for domain, enforced by Caddy on the next
// ingress reconcile pass.
func (c *Client) SetDomainErrorPage(ctx context.Context, name, domain string, req SetDomainErrorPageRequest) (DomainErrorPagesResource, error) {
	var out DomainErrorPagesResource
	err := c.do(ctx, http.MethodPut, domainErrorPagesPath(name, domain), req, &out)
	return out, err
}

// ClearDomainErrorPage calls DELETE
// /api/v1/apps/{name}/domains/{domain}/error-pages?status_code=<code>:
// removes domain's mapping for one status code.
func (c *Client) ClearDomainErrorPage(ctx context.Context, name, domain string, statusCode int) (DomainErrorPagesResource, error) {
	q := url.Values{}
	q.Set("status_code", strconv.Itoa(statusCode))
	var out DomainErrorPagesResource
	err := c.do(ctx, http.MethodDelete, domainErrorPagesPath(name, domain)+"?"+q.Encode(), nil, &out)
	return out, err
}

// ClearDomainErrorPages calls DELETE
// /api/v1/apps/{name}/domains/{domain}/error-pages: removes every custom
// error page configured for domain.
func (c *Client) ClearDomainErrorPages(ctx context.Context, name, domain string) (DomainErrorPagesResource, error) {
	var out DomainErrorPagesResource
	err := c.do(ctx, http.MethodDelete, domainErrorPagesPath(name, domain), nil, &out)
	return out, err
}

// CheckDomain calls GET /api/v1/apps/{name}/domains/{domain}/check: a
// real DNS lookup reporting whether domain currently resolves to this
// control plane's own advertised address.
func (c *Client) CheckDomain(ctx context.Context, name, domain string) (DomainCheckResource, error) {
	var out DomainCheckResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/domains/"+PathEscape(domain)+"/check", nil, &out)
	return out, err
}

// CheckDomainByName calls POST /api/v1/domains/{domain}/dns-check: a fresh DNS
// lookup for a domain without naming its app.
func (c *Client) CheckDomainByName(ctx context.Context, domain string) (DomainCheckResource, error) {
	var out DomainCheckResource
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/"+PathEscape(domain)+"/dns-check", nil, &out)
	return out, err
}

// TriggerBackup calls POST /api/v1/databases/{name}/backups: starts a
// real backup of name to targetID and returns as soon as the attempt is
// recorded and under way, not once the dump and upload actually finish.
// ListBackups is how a caller finds out whether it did.
func (c *Client) TriggerBackup(ctx context.Context, name, targetID string) (BackupHistoryResource, error) {
	return c.TriggerBackupLabeled(ctx, name, targetID, "")
}

// TriggerBackupLabeled is TriggerBackup with a short operator label shown in backup lists.
func (c *Client) TriggerBackupLabeled(ctx context.Context, name, targetID, label string) (BackupHistoryResource, error) {
	var out BackupHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/backups", TriggerBackupRequest{TargetID: targetID, Label: label}, &out)
	return out, err
}

// SetBackupSchedule calls PUT /api/v1/databases/{name}/backup-schedule:
// configures a recurring backup, replacing any previously configured
// schedule for name.
func (c *Client) SetBackupSchedule(ctx context.Context, name string, req SetBackupScheduleRequest) (BackupScheduleResource, error) {
	var out BackupScheduleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/backup-schedule", req, &out)
	return out, err
}

// ClearBackupSchedule calls DELETE
// /api/v1/databases/{name}/backup-schedule: returns name to its default
// "no scheduled backup configured" state. Past backup_history rows are
// untouched, only the going-forward configuration.
func (c *Client) ClearBackupSchedule(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/backup-schedule", nil, nil)
}

// ListBackups calls GET /api/v1/databases/{name}/backups: the full
// backup attempt history for one database.
func (c *Client) ListBackups(ctx context.Context, name string, opts ListBackupsOptions) ([]BackupHistoryResource, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/backups"
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Before != "" {
		q.Set("before", opts.Before)
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out []BackupHistoryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ListAllBackups calls GET /api/v1/backups: the instance-wide backup
// attempt history across every database and app volume, the aggregated
// counterpart of ListBackups/ListVolumeBackups.
func (c *Client) ListAllBackups(ctx context.Context, opts ListBackupsOptions) ([]BackupHistoryResource, error) {
	path := "/api/v1/backups"
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Before != "" {
		q.Set("before", opts.Before)
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out []BackupHistoryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// VerifyBackup calls POST /api/v1/databases/{name}/backups/{historyId}/verify:
// re-downloads a previously succeeded backup and checks it for corruption,
// returning as soon as the attempt is recorded and under way, not once the
// download and checks actually finish. ListBackupVerifications is how a
// caller finds out whether it passed.
func (c *Client) VerifyBackup(ctx context.Context, name, historyID string) (BackupVerificationResource, error) {
	var out BackupVerificationResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/backups/"+PathEscape(historyID)+"/verify", nil, &out)
	return out, err
}

// ListBackupVerifications calls
// GET /api/v1/databases/{name}/backups/{historyId}/verifications: every
// verification attempt made against one backup, newest first.
func (c *Client) ListBackupVerifications(ctx context.Context, name, historyID string) ([]BackupVerificationResource, error) {
	var out []BackupVerificationResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/backups/"+PathEscape(historyID)+"/verifications", nil, &out)
	return out, err
}

// DeleteBackup calls DELETE /api/v1/databases/{name}/backups/{historyId}:
// permanently deletes one specific archived backup attempt, both its
// stored object and its history row, rather than waiting for retention
// to age it out. Irreversible; callers must gate this behind their own
// explicit confirmation before ever reaching it.
func (c *Client) DeleteBackup(ctx context.Context, name, historyID string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/backups/"+PathEscape(historyID), nil, nil)
}

// SetBackupPinned calls PUT (pin) or DELETE (unpin) on /api/v1/databases/{name}/backups/{historyId}/pin.
func (c *Client) SetBackupPinned(ctx context.Context, name, historyID string, pinned bool) error {
	method := http.MethodDelete
	if pinned {
		method = http.MethodPut
	}
	return c.do(ctx, method, "/api/v1/databases/"+PathEscape(name)+"/backups/"+PathEscape(historyID)+"/pin", nil, nil)
}

// TriggerRestore calls POST /api/v1/databases/{name}/restore: overwrites
// name's live data in place from a previously succeeded backup attempt.
// The single most destructive call this Client makes; callers must gate
// this behind their own explicit confirmation before ever reaching it.
func (c *Client) TriggerRestore(ctx context.Context, name, backupID string) (RestoreHistoryResource, error) {
	var out RestoreHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore", TriggerRestoreRequest{BackupID: backupID}, &out)
	return out, err
}

// EnablePITR calls POST /api/v1/databases/{name}/pitr: turns on
// continuous WAL archiving for name going forward.
func (c *Client) EnablePITR(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/pitr", nil, nil)
}

// SetBaseBackupSchedule calls POST /api/v1/databases/{name}/pitr with a
// base backup cron; an empty schedule clears it.
func (c *Client) SetBaseBackupSchedule(ctx context.Context, name, schedule, targetID string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/pitr", PITRBaseBackupScheduleRequest{BaseBackupSchedule: &schedule, BaseBackupTargetID: targetID}, nil)
}

// DisablePITR calls DELETE /api/v1/databases/{name}/pitr.
func (c *Client) DisablePITR(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/pitr", nil, nil)
}

// GetPITRStatus calls GET /api/v1/databases/{name}/pitr: whether PITR
// is enabled and, if so, the currently recoverable window.
func (c *Client) GetPITRStatus(ctx context.Context, name string) (PITRStatusResource, error) {
	var out PITRStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/pitr", nil, &out)
	return out, err
}

// TriggerBaseBackup calls POST /api/v1/databases/{name}/base-backups:
// starts a real physical base backup, the point-in-time-restore
// counterpart of TriggerBackup.
func (c *Client) TriggerBaseBackup(ctx context.Context, name, targetID string) (BaseBackupHistoryResource, error) {
	var out BaseBackupHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/base-backups", TriggerBaseBackupRequest{TargetID: targetID}, &out)
	return out, err
}

// ListBaseBackups calls GET /api/v1/databases/{name}/base-backups.
func (c *Client) ListBaseBackups(ctx context.Context, name string) ([]BaseBackupHistoryResource, error) {
	var out []BaseBackupHistoryResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/base-backups", nil, &out)
	return out, err
}

// TriggerPITRRestore calls POST /api/v1/databases/{name}/pitr-restore:
// starts a real point-in-time restore to targetTime, replaying archived
// WAL forward from baseBackupID.
func (c *Client) TriggerPITRRestore(ctx context.Context, name, baseBackupID, targetTime, restoreAs string) (PITRRestoreHistoryResource, error) {
	var out PITRRestoreHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/pitr-restore", TriggerPITRRestoreRequest{BaseBackupID: baseBackupID, TargetTime: targetTime, RestoreAs: restoreAs}, &out)
	return out, err
}

// volumeBackupsPath builds /api/v1/apps/{name}/volumes/{volume}/backups,
// shared by every app service volume backup method below, the same
// path-building-helper shape domainAuthPath already establishes for its
// own two-segment resource path.
func volumeBackupsPath(name, volume string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/volumes/" + PathEscape(volume) + "/backups"
}

// TriggerVolumeBackup calls
// POST /api/v1/apps/{name}/volumes/{volume}/backups: the app service
// volume counterpart of TriggerBackup.
func (c *Client) TriggerVolumeBackup(ctx context.Context, name, volume, targetID string) (BackupHistoryResource, error) {
	var out BackupHistoryResource
	err := c.do(ctx, http.MethodPost, volumeBackupsPath(name, volume), TriggerBackupRequest{TargetID: targetID}, &out)
	return out, err
}

// TriggerVolumeBackupIncludingExcluded also backs up the paths the volume policy leaves out.
func (c *Client) TriggerVolumeBackupIncludingExcluded(ctx context.Context, name, volume, targetID string) (BackupHistoryResource, error) {
	var out BackupHistoryResource
	req := struct {
		TargetID        string `json:"target_id"`
		IncludeExcluded bool   `json:"include_excluded"`
	}{TargetID: targetID, IncludeExcluded: true}
	err := c.do(ctx, http.MethodPost, volumeBackupsPath(name, volume), req, &out)
	return out, err
}

// ListVolumeBackups calls GET /api/v1/apps/{name}/volumes/{volume}/backups:
// the app service volume counterpart of ListBackups.
func (c *Client) ListVolumeBackups(ctx context.Context, name, volume string, opts ListBackupsOptions) ([]BackupHistoryResource, error) {
	path := volumeBackupsPath(name, volume)
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Before != "" {
		q.Set("before", opts.Before)
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out []BackupHistoryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetVolumeBackupSchedule calls
// GET /api/v1/apps/{name}/volumes/{volume}/backup-schedule: the app
// service volume counterpart of the schedule fields riding along on
// GET .../databases/{name} for a database (a service can have many
// volumes, so there is no single app resource to embed this in, hence
// its own dedicated GET here).
func (c *Client) GetVolumeBackupSchedule(ctx context.Context, name, volume string) (VolumeBackupScheduleResource, error) {
	var out VolumeBackupScheduleResource
	err := c.do(ctx, http.MethodGet, volumeBackupSchedulePath(name, volume), nil, &out)
	return out, err
}

// volumeBackupSchedulePath builds
// /api/v1/apps/{name}/volumes/{volume}/backup-schedule.
func volumeBackupSchedulePath(name, volume string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/volumes/" + PathEscape(volume) + "/backup-schedule"
}

// SetVolumeBackupSchedule calls
// PUT /api/v1/apps/{name}/volumes/{volume}/backup-schedule: the app
// service volume counterpart of SetBackupSchedule.
func (c *Client) SetVolumeBackupSchedule(ctx context.Context, name, volume string, req SetVolumeBackupScheduleRequest) (VolumeBackupScheduleResource, error) {
	var out VolumeBackupScheduleResource
	err := c.do(ctx, http.MethodPut, volumeBackupSchedulePath(name, volume), req, &out)
	return out, err
}

// ClearVolumeBackupSchedule calls
// DELETE /api/v1/apps/{name}/volumes/{volume}/backup-schedule: the app
// service volume counterpart of ClearBackupSchedule.
func (c *Client) ClearVolumeBackupSchedule(ctx context.Context, name, volume string) error {
	return c.do(ctx, http.MethodDelete, volumeBackupSchedulePath(name, volume), nil, nil)
}

// PauseBackupSchedule and ResumeBackupSchedule call POST .../databases/{name}/backup-schedule/pause|resume.
func (c *Client) PauseBackupSchedule(ctx context.Context, name string, paused bool) (BackupScheduleResource, error) {
	var out BackupScheduleResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/backup-schedule/"+pauseVerb(paused), nil, &out)
	return out, err
}

// PauseVolumeBackupSchedule calls POST .../volumes/{volume}/backup-schedule/pause|resume.
func (c *Client) PauseVolumeBackupSchedule(ctx context.Context, name, volume string, paused bool) (VolumeBackupScheduleResource, error) {
	var out VolumeBackupScheduleResource
	err := c.do(ctx, http.MethodPost, volumeBackupSchedulePath(name, volume)+"/"+pauseVerb(paused), nil, &out)
	return out, err
}

func pauseVerb(paused bool) string {
	if paused {
		return "pause"
	}
	return "resume"
}

// VerifyVolumeBackup calls
// POST /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/verify:
// the app service volume counterpart of VerifyBackup.
func (c *Client) VerifyVolumeBackup(ctx context.Context, name, volume, historyID string) (BackupVerificationResource, error) {
	var out BackupVerificationResource
	err := c.do(ctx, http.MethodPost, volumeBackupsPath(name, volume)+"/"+PathEscape(historyID)+"/verify", nil, &out)
	return out, err
}

// ListVolumeBackupVerifications calls
// GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/verifications:
// the app service volume counterpart of ListBackupVerifications.
func (c *Client) ListVolumeBackupVerifications(ctx context.Context, name, volume, historyID string) ([]BackupVerificationResource, error) {
	var out []BackupVerificationResource
	err := c.do(ctx, http.MethodGet, volumeBackupsPath(name, volume)+"/"+PathEscape(historyID)+"/verifications", nil, &out)
	return out, err
}

// DeleteVolumeBackup calls
// DELETE /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}: the
// app service volume counterpart of DeleteBackup.
func (c *Client) DeleteVolumeBackup(ctx context.Context, name, volume, historyID string) error {
	return c.do(ctx, http.MethodDelete, volumeBackupsPath(name, volume)+"/"+PathEscape(historyID), nil, nil)
}

// TriggerVolumeRestore calls
// POST /api/v1/apps/{name}/volumes/{volume}/restore: overwrites the
// named app service volume's live contents in place from a previously
// succeeded backup attempt, the app service volume counterpart of
// TriggerRestore. The same "single most destructive call" warning
// TriggerRestore's own doc comment gives applies identically here.
func (c *Client) TriggerVolumeRestore(ctx context.Context, name, volume string, req TriggerVolumeRestoreRequest) (RestoreHistoryResource, error) {
	var out RestoreHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/volumes/"+PathEscape(volume)+"/restore", req, &out)
	return out, err
}

// TriggerCloneRestore calls POST /api/v1/databases/{name}/restore-as-new:
// the non-destructive counterpart to TriggerRestore above. Creates a
// brand-new database and restores a previously succeeded backup of name
// into it, never touching name's own live data.
func (c *Client) TriggerCloneRestore(ctx context.Context, name string, req TriggerCloneRestoreRequest) (CloneRestoreResource, error) {
	var out CloneRestoreResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore-as-new", req, &out)
	return out, err
}

// CreateDatabaseBranch calls POST /api/v1/databases/{name}/branches: a new
// independent database from a backup or point in time. The source is never written.
func (c *Client) CreateDatabaseBranch(ctx context.Context, name string, req CreateDatabaseBranchRequest) (DatabaseBranchResource, error) {
	var out DatabaseBranchResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/branches", req, &out)
	return out, err
}

// TriggerVolumeCloneRestore calls
// POST /api/v1/apps/{name}/volumes/{volume}/restore-as-new: the app
// service volume counterpart of TriggerCloneRestore. Creates a brand-new,
// standalone Docker volume and restores a previously succeeded backup of
// name/volume into it, never touching that volume's own live contents.
func (c *Client) TriggerVolumeCloneRestore(ctx context.Context, name, volume string, req TriggerVolumeCloneRestoreRequest) (VolumeCloneRestoreResource, error) {
	var out VolumeCloneRestoreResource
	path := "/api/v1/apps/" + PathEscape(name) + "/volumes/" + PathEscape(volume) + "/restore-as-new"
	err := c.do(ctx, http.MethodPost, path, req, &out)
	return out, err
}

// GetSession calls GET /api/v1/auth/session using this Client's bearer
// token, exactly the same auth mechanism every other method on this
// type uses. The server gates this route with requireAuth,
// session-cookie-only, by explicit design (internal/api/account.go's
// handleGetSession doc comment), so a call made through this method
// always gets back a real, honest 401 "authentication required" for a
// bearer-token caller, not a client-side bug.
func (c *Client) GetSession(ctx context.Context) (SessionInfoResource, error) {
	var out SessionInfoResource
	err := c.do(ctx, http.MethodGet, "/api/v1/auth/session", nil, &out)
	return out, err
}

// Whoami calls GET /api/v1/auth/whoami, which accepts a bearer token as
// well as a session cookie.
func (c *Client) Whoami(ctx context.Context) (WhoamiResource, error) {
	var out WhoamiResource
	err := c.do(ctx, http.MethodGet, "/api/v1/auth/whoami", nil, &out)
	return out, err
}

// MyAccess calls GET /api/v1/auth/my-access: the caller's own tier, teams,
// attached policies and per-area capabilities.
func (c *Client) MyAccess(ctx context.Context) (MyAccessResource, error) {
	var out MyAccessResource
	err := c.do(ctx, http.MethodGet, "/api/v1/auth/my-access", nil, &out)
	return out, err
}

// MintSessionLink calls POST /api/v1/auth/session-links using this
// Client's bearer token, which must hold AbilityRoot: minting a session
// link is root-equivalent since redeeming it establishes a session with
// the minting caller's own abilities. The returned token is a one-time
// secret, the same contract CreateNodeJoinToken's own doc comment
// describes.
func (c *Client) MintSessionLink(ctx context.Context) (SessionLinkResource, error) {
	var out SessionLinkResource
	err := c.do(ctx, http.MethodPost, "/api/v1/auth/session-links", nil, &out)
	return out, err
}

// SetSecret calls PUT /api/v1/apps/{name}/secrets/{key}. No response
// body beyond the status (internal/api/secrets.go's handleSetSecret
// returns 204 on success), matching that handler's own doc comment on
// why a secret's value is never echoed back. overwriteLocked bypasses
// the server's 409-if-locked guard, the same escape hatch the dashboard's
// SecretsEditor exposes.
func (c *Client) SetSecret(ctx context.Context, name, key, value string, overwriteLocked bool) error {
	if err := PrecheckEnv(map[string]string{key: value}, true); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key), SetSecretRequest{Value: value, OverwriteLocked: overwriteLocked}, nil)
}

// SetSecretWithBuildTime is SetSecret plus an explicit build_time flag
// (whether build.secrets may mount the secret).
func (c *Client) SetSecretWithBuildTime(ctx context.Context, name, key, value string, overwriteLocked, buildTime bool) error {
	if err := PrecheckEnv(map[string]string{key: value}, true); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key), SetSecretRequest{Value: value, OverwriteLocked: overwriteLocked, BuildTime: &buildTime}, nil)
}

// SetSecretUndeclared stores a value without declaring the key as env, so only a credential broker reads it.
func (c *Client) SetSecretUndeclared(ctx context.Context, name, key, value string, overwriteLocked bool) error {
	if err := PrecheckEnv(map[string]string{key: value}, true); err != nil {
		return err
	}
	declare := false
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key), SetSecretRequest{Value: value, OverwriteLocked: overwriteLocked, DeclareEnv: &declare}, nil)
}

// SetSecretBuildTime calls POST /api/v1/apps/{name}/secrets/{key}/build-time:
// opts an existing secret in or out of build.secrets.
func (c *Client) SetSecretBuildTime(ctx context.Context, name, key string, buildTime bool) error {
	return c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key)+"/build-time", SetSecretBuildTimeRequest{BuildTime: buildTime}, nil)
}

// ListSecrets calls GET /api/v1/apps/{name}/secrets: every known secret
// key for the app with its locked state, never a value.
func (c *Client) ListSecrets(ctx context.Context, name string) ([]SecretKeyResource, error) {
	var out []SecretKeyResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/secrets", nil, &out)
	return out, err
}

// StaleSecretResource is one secret older than the rotation warning age.
type StaleSecretResource struct {
	Scope     string `json:"scope"`
	Owner     string `json:"owner"`
	Key       string `json:"key"`
	UpdatedAt string `json:"updated_at"`
	AgeDays   int    `json:"age_days"`
}

// StaleSecretsResponse is the response of GET /api/v1/secrets/stale.
type StaleSecretsResponse struct {
	MaxAgeDays int                   `json:"max_age_days"`
	Total      int                   `json:"total"`
	Items      []StaleSecretResource `json:"items"`
}

// StaleSecrets calls GET /api/v1/secrets/stale: names and set times only.
func (c *Client) StaleSecrets(ctx context.Context) (StaleSecretsResponse, error) {
	var out StaleSecretsResponse
	err := c.do(ctx, http.MethodGet, "/api/v1/secrets/stale", nil, &out)
	return out, err
}

// EnvFixResource is how an env finding can be fixed: type is auto or manual.
type EnvFixResource struct {
	Type   string `json:"type"`
	Action string `json:"action"`
}

// EnvFindingResource is one problem found in an app's variables.
type EnvFindingResource struct {
	Kind     string         `json:"kind"`
	Key      string         `json:"key"`
	Severity string         `json:"severity"`
	Detail   string         `json:"detail,omitempty"`
	Fix      EnvFixResource `json:"fix"`
}

// EnvCheckResource is the response of the env check calls.
type EnvCheckResource struct {
	Findings []EnvFindingResource `json:"findings"`
}

// EnvChangeResource is one key-level env edit, never carrying a value.
type EnvChangeResource struct {
	ID     int64  `json:"id"`
	At     string `json:"at"`
	Actor  string `json:"actor"`
	Key    string `json:"key"`
	Action string `json:"action"`
	Source string `json:"source"`
}

// CheckEnv calls GET /api/v1/apps/{name}/env/check.
func (c *Client) CheckEnv(ctx context.Context, name string) (EnvCheckResource, error) {
	var out EnvCheckResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/env/check", nil, &out)
	return out, err
}

// FixEnv calls POST /api/v1/apps/{name}/env/check/fix and returns the findings that remain.
func (c *Client) FixEnv(ctx context.Context, name, kind, key string) (EnvCheckResource, error) {
	var out EnvCheckResource
	body := map[string]string{"kind": kind, "key": key}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/env/check/fix", body, &out)
	return out, err
}

// ListEnvHistory calls GET /api/v1/apps/{name}/env/history.
func (c *Client) ListEnvHistory(ctx context.Context, name string, limit int) ([]EnvChangeResource, error) {
	var out struct {
		Changes []EnvChangeResource `json:"changes"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/env/history?limit="+strconv.Itoa(limit), nil, &out)
	return out.Changes, err
}

// SetSecretLock calls POST /api/v1/apps/{name}/secrets/{key}/lock:
// toggles the accidental-overwrite guard SetSecret's overwriteLocked
// bypasses. Reversible either direction, not a permanent write-once
// marker.
func (c *Client) SetSecretLock(ctx context.Context, name, key string, locked bool) error {
	return c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key)+"/lock", SetSecretLockRequest{Locked: locked}, nil)
}

// ListIntegrationCatalog calls GET /api/v1/integrations: the full
// internal/integrations.Catalog, global and read-only.
func (c *Client) ListIntegrationCatalog(ctx context.Context) ([]IntegrationCatalogEntryResource, error) {
	var out []IntegrationCatalogEntryResource
	err := c.do(ctx, http.MethodGet, "/api/v1/integrations", nil, &out)
	return out, err
}

// ListAppIntegrations calls GET /api/v1/apps/{name}/integrations: every
// catalog integration attached to name.
func (c *Client) ListAppIntegrations(ctx context.Context, name string) ([]AppIntegrationResource, error) {
	var out []AppIntegrationResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/integrations", nil, &out)
	return out, err
}

// AttachAppIntegration calls POST /api/v1/apps/{name}/integrations:
// attaches integrationKey with the given field values, storing them
// through the same envelope encryption every other app secret uses.
func (c *Client) AttachAppIntegration(ctx context.Context, name, integrationKey string, fields map[string]string) (AppIntegrationResource, error) {
	var out AppIntegrationResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/integrations", AttachAppIntegrationRequest{IntegrationKey: integrationKey, Fields: fields}, &out)
	return out, err
}

// DetachAppIntegration calls DELETE /api/v1/apps/{name}/integrations/{id}:
// id is the attachment's own ID (from ListAppIntegrations), not the
// catalog key.
func (c *Client) DetachAppIntegration(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/integrations/"+PathEscape(id), nil, nil)
}

// GetGitSource calls GET /api/v1/apps/{name}/git-source.
func (c *Client) GetGitSource(ctx context.Context, name string) (GitSourceResource, error) {
	var out GitSourceResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/git-source", nil, &out)
	return out, err
}

// SetGitSource calls PUT /api/v1/apps/{name}/git-source: connects a repo
// (creating a new webhook secret) the first time it's called for an
// app, or edits the connection on every call after.
func (c *Client) SetGitSource(ctx context.Context, name string, req SetGitSourceRequest) (GitSourceResource, error) {
	var out GitSourceResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/git-source", req, &out)
	return out, err
}

// UpdateGitSource changes only the given fields of a git source (SetGitSourceRequest JSON names); the
// server keeps every other stored value. With no source yet it connects one.
func (c *Client) UpdateGitSource(ctx context.Context, name string, fields map[string]any) (GitSourceResource, error) {
	var out GitSourceResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/git-source?keep_unset=true", fields, &out)
	return out, err
}

// SetGitSourceBuild calls PUT /api/v1/apps/{name}/git-source/build.
func (c *Client) SetGitSourceBuild(ctx context.Context, name string, req SetGitSourceBuildRequest) (GitSourceResource, error) {
	var out GitSourceResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/git-source/build", req, &out)
	return out, err
}

// DetectGitSourceBuild calls POST /api/v1/apps/{name}/git-source/detect.
func (c *Client) DetectGitSourceBuild(ctx context.Context, name, branch string) (GitBuildDetection, error) {
	var out GitBuildDetection
	body := map[string]string{}
	if branch != "" {
		body["branch"] = branch
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/git-source/detect", body, &out)
	return out, err
}

// GitSourceAffected calls POST /api/v1/apps/{name}/git-source/affected.
func (c *Client) GitSourceAffected(ctx context.Context, name, branch string, files []string) (GitSourceAffected, error) {
	var out GitSourceAffected
	body := map[string]any{"files": files}
	if branch != "" {
		body["branch"] = branch
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/git-source/affected", body, &out)
	return out, err
}

// GitSourcePreviewRange previews what the commits between base and head rebuild.
func (c *Client) GitSourcePreviewRange(ctx context.Context, name, branch, base, head string) (GitSourceAffected, error) {
	var out GitSourceAffected
	body := map[string]any{"base": base, "head": head}
	if branch != "" {
		body["branch"] = branch
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/git-source/affected", body, &out)
	return out, err
}

// GitPushDecisions calls GET /api/v1/apps/{name}/git-source/decisions.
func (c *Client) GitPushDecisions(ctx context.Context, name string) ([]GitPushDecision, error) {
	var out []GitPushDecision
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/git-source/decisions", nil, &out)
	return out, err
}

// GetAppSchedule calls GET /api/v1/apps/{name}/schedule.
func (c *Client) GetAppSchedule(ctx context.Context, name string) (AppScheduleResource, error) {
	var out AppScheduleResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/schedule", nil, &out)
	return out, err
}

// SetAppSchedule calls PUT /api/v1/apps/{name}/schedule: sets or replaces
// the app's recurring redeploy schedule.
func (c *Client) SetAppSchedule(ctx context.Context, name string, req SetAppScheduleRequest) (AppScheduleResource, error) {
	var out AppScheduleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/schedule", req, &out)
	return out, err
}

// ListAppScheduleHistory calls GET /api/v1/apps/{name}/schedule/history.
// limit <= 0 uses the server default.
func (c *Client) ListAppScheduleHistory(ctx context.Context, name string, limit int) ([]AppScheduleHistoryEntry, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/schedule/history"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out []AppScheduleHistoryEntry
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// CreateScheduledDeploy calls POST /api/v1/apps/{name}/scheduled-deploys.
func (c *Client) CreateScheduledDeploy(ctx context.Context, name string, req ScheduledDeployRequest) (ScheduledDeploy, error) {
	var out ScheduledDeploy
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/scheduled-deploys", req, &out)
	return out, err
}

// ListScheduledDeploys calls GET /api/v1/apps/{name}/scheduled-deploys; status is an optional comma list.
func (c *Client) ListScheduledDeploys(ctx context.Context, name, status string) ([]ScheduledDeploy, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/scheduled-deploys"
	if status != "" {
		path += "?status=" + url.QueryEscape(status)
	}
	var out []ScheduledDeploy
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// CancelScheduledDeploy calls DELETE /api/v1/apps/{name}/scheduled-deploys/{id}.
func (c *Client) CancelScheduledDeploy(ctx context.Context, name, id string) (ScheduledDeploy, error) {
	var out ScheduledDeploy
	err := c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/scheduled-deploys/"+PathEscape(id), nil, &out)
	return out, err
}

// SetGitDeploySettings calls PUT /api/v1/apps/{name}/git-source/deploy-settings.
func (c *Client) SetGitDeploySettings(ctx context.Context, name string, req SetGitDeploySettingsRequest) (GitDeploySettings, error) {
	var out GitDeploySettings
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/git-source/deploy-settings", req, &out)
	return out, err
}

// DeleteGitSource calls DELETE /api/v1/apps/{name}/git-source.
func (c *Client) DeleteGitSource(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/git-source", nil, nil)
}

// RotateGitSourceWebhookSecret calls POST
// /api/v1/apps/{name}/git-source/rotate-webhook-secret: mints a fresh
// webhook secret without touching repo_url/branch/build config. The
// returned resource's WebhookSecret is populated this one time, the
// caller's only chance to see it. revokeOld drops any previous secret at once.
func (c *Client) RotateGitSourceWebhookSecret(ctx context.Context, name string, revokeOld bool) (GitSourceResource, error) {
	var out GitSourceResource
	var body any
	if revokeOld {
		body = map[string]bool{"revoke_old": true}
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/git-source/rotate-webhook-secret", body, &out)
	return out, err
}

// ListWebhookDeliveries calls GET /api/v1/apps/{name}/webhook-deliveries:
// recent inbound git-provider webhook requests for name, newest first.
func (c *Client) ListWebhookDeliveries(ctx context.Context, name string, opts ListWebhookDeliveriesOptions) ([]WebhookDeliveryResource, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/webhook-deliveries"
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Before != "" {
		q.Set("before", opts.Before)
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out []WebhookDeliveryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ReplayWebhookDelivery calls
// POST /api/v1/apps/{name}/webhook-deliveries/{id}/replay: re-runs a
// stored delivery's exact payload through the same processing a live
// webhook takes, which can trigger a real build and deploy.
func (c *Client) ReplayWebhookDelivery(ctx context.Context, name, id string) (ReplayWebhookDeliveryResult, error) {
	var out ReplayWebhookDeliveryResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/webhook-deliveries/"+PathEscape(id)+"/replay", nil, &out)
	return out, err
}

// CompareDeploys calls GET /api/v1/apps/{name}/deploys/compare: a
// before/after diff of deploy attempt from against to, or against the
// app's current live state when to is empty.
func (c *Client) CompareDeploys(ctx context.Context, name, from, to string) (DeployCompareResource, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/deploys/compare"
	q := url.Values{}
	q.Set("from", from)
	if to != "" {
		q.Set("to", to)
	}
	path += "?" + q.Encode()

	var out DeployCompareResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// PendingDeployDiff calls GET .../deploys/compare?pending=true: what the next
// deploy would change against the last successful one, env keys only. image
// empty means the app's current desired image.
func (c *Client) PendingDeployDiff(ctx context.Context, name, image string) (DeployCompareResource, error) {
	q := url.Values{}
	q.Set("pending", "true")
	if image != "" {
		q.Set("image", image)
	}
	var out DeployCompareResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploys/compare?"+q.Encode(), nil, &out)
	return out, err
}

// DeployBisect calls GET .../deploys/bisect: the next release to try between the good and bad marks.
func (c *Client) DeployBisect(ctx context.Context, name string, good, bad, skip []string) (DeployBisectResource, error) {
	q := url.Values{"good": good, "bad": bad, "skip": skip}
	var out DeployBisectResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploys/bisect?"+q.Encode(), nil, &out)
	return out, err
}

// ReleaseNotes calls GET /api/v1/apps/{name}/deploys/release-notes: the
// commits between two deploys, grouped by conventional-commit type. to
// empty means the newest deploy that recorded a commit.
func (c *Client) ReleaseNotes(ctx context.Context, name, from, to string) (ReleaseNotesResource, error) {
	q := url.Values{}
	q.Set("from", from)
	if to != "" {
		q.Set("to", to)
	}
	var out ReleaseNotesResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploys/release-notes?"+q.Encode(), nil, &out)
	return out, err
}

// PreviewPromotion calls GET /api/v1/apps/{name}/promote/preview: what
// promoting name's current image into environmentID would change,
// without applying it. target disambiguates when more than one app in
// environmentID belongs to the same project; leave it empty to let the
// server auto-discover the sole candidate.
func (c *Client) PreviewPromotion(ctx context.Context, name, environmentID, target string) (PromotePreviewResource, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/promote/preview"
	q := url.Values{}
	q.Set("to", environmentID)
	if target != "" {
		q.Set("target", target)
	}
	path += "?" + q.Encode()

	var out PromotePreviewResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// PromoteApp calls POST /api/v1/apps/{name}/promote: points the
// resolved target app's image at name's current image and redeploys it.
func (c *Client) PromoteApp(ctx context.Context, name string, req PromoteAppRequest) (DeployTriggerResult, error) {
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/promote", req, &out)
	return out, err
}

// ListServiceTemplates calls GET /api/v1/service-templates: the full
// catalog, without each entry's Compose body (see ServiceTemplateListItem).
func (c *Client) ListServiceTemplates(ctx context.Context) ([]ServiceTemplateListItem, error) {
	return c.ListServiceTemplatesFiltered(ctx, TemplateListFilter{})
}

// ListServiceTemplatesFiltered is ListServiceTemplates with the server side filters.
func (c *Client) ListServiceTemplatesFiltered(ctx context.Context, f TemplateListFilter) ([]ServiceTemplateListItem, error) {
	q := url.Values{}
	if f.LicenseClass != "" {
		q.Set("license_class", f.LicenseClass)
	}
	if f.VerifiedOnly {
		q.Set("verified", "true")
	}
	if f.Arch != "" {
		q.Set("arch", f.Arch)
	}
	if f.HideDeprecated {
		q.Set("include_deprecated", "false")
	}
	if f.NeedsDomain != "" {
		q.Set("needs_domain", f.NeedsDomain)
	}
	if f.Tag != "" {
		q.Set("tag", f.Tag)
	}
	path := "/api/v1/service-templates"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out []ServiceTemplateListItem
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetServiceTemplate calls GET /api/v1/service-templates/{id}: one
// catalog entry, including its full compose.yaml body. Also resolves an
// operator-defined custom template id (resolveTemplate,
// internal/api/service_templates.go), so this is the same call whether
// id came from ListServiceTemplates or ListCustomTemplates below.
func (c *Client) GetServiceTemplate(ctx context.Context, id string) (ServiceTemplateDetail, error) {
	var out ServiceTemplateDetail
	err := c.do(ctx, http.MethodGet, "/api/v1/service-templates/"+PathEscape(id), nil, &out)
	return out, err
}

// SaveAppAsTemplate calls POST /api/v1/apps/{name}/save-as-template
// (internal/api/service_templates_custom.go): derives a compose.yaml
// from name's current desired state and saves it as a reusable,
// operator-defined template. No secret, database, or vault-backed env
// value is ever captured, only the key name (see compose.
// FromDesiredServices' own doc comment); result.RequiredEnvKeys lists
// exactly which keys will need a real value before this template can
// deploy.
func (c *Client) SaveAppAsTemplate(ctx context.Context, name string, req SaveAppAsTemplateRequest) (CustomTemplateDetail, error) {
	var out CustomTemplateDetail
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/save-as-template", req, &out)
	return out, err
}

// ListCustomTemplates calls GET /api/v1/templates/custom: every
// operator-defined template, without each one's compose body (see
// GetServiceTemplate for the full body).
func (c *Client) ListCustomTemplates(ctx context.Context) ([]CustomTemplateListItem, error) {
	var out []CustomTemplateListItem
	err := c.do(ctx, http.MethodGet, "/api/v1/templates/custom", nil, &out)
	return out, err
}

// DeleteCustomTemplate calls DELETE /api/v1/templates/custom/{id}.
func (c *Client) DeleteCustomTemplate(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/templates/custom/"+PathEscape(id), nil, nil)
}

// backupTargetsCollectionPath builds /api/v1/backup-targets, and
// backupTargetPath builds that same path plus /{id}: shared by every
// backup-target method below, the same "one place the URL segment lives"
// reasoning scheduledTasksCollectionPath's own doc comment gives.
func backupTargetsCollectionPath() string {
	return "/api/v1/backup-targets"
}

func backupTargetPath(id string) string {
	return backupTargetsCollectionPath() + "/" + PathEscape(id)
}

// CreateBackupTarget calls POST /api/v1/backup-targets.
func (c *Client) CreateBackupTarget(ctx context.Context, req CreateBackupTargetRequest) (BackupTargetResource, error) {
	var out BackupTargetResource
	err := c.do(ctx, http.MethodPost, backupTargetsCollectionPath(), req, &out)
	return out, err
}

// ListBackupTargets calls GET /api/v1/backup-targets.
func (c *Client) ListBackupTargets(ctx context.Context) ([]BackupTargetResource, error) {
	var out []BackupTargetResource
	err := c.do(ctx, http.MethodGet, backupTargetsCollectionPath(), nil, &out)
	return out, err
}

// GetBackupTarget calls GET /api/v1/backup-targets/{id}.
func (c *Client) GetBackupTarget(ctx context.Context, id string) (BackupTargetResource, error) {
	var out BackupTargetResource
	err := c.do(ctx, http.MethodGet, backupTargetPath(id), nil, &out)
	return out, err
}

// UpdateBackupTarget calls PUT /api/v1/backup-targets/{id}: a full
// replace of name/provider/endpoint/region/bucket, matching
// handleUpdateBackupTarget's own contract. Credentials rotate only when
// req carries both AccessKeyID and SecretAccessKey.
func (c *Client) UpdateBackupTarget(ctx context.Context, id string, req UpdateBackupTargetRequest) (BackupTargetResource, error) {
	var out BackupTargetResource
	err := c.do(ctx, http.MethodPut, backupTargetPath(id), req, &out)
	return out, err
}

// DeleteBackupTarget calls DELETE /api/v1/backup-targets/{id}.
func (c *Client) DeleteBackupTarget(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, backupTargetPath(id), nil, nil)
}

// GetBackupTargetEncryption calls GET /api/v1/backup-targets/{id}/encryption.
func (c *Client) GetBackupTargetEncryption(ctx context.Context, id string) (BackupTargetEncryptionResource, error) {
	var out BackupTargetEncryptionResource
	err := c.do(ctx, http.MethodGet, backupTargetPath(id)+"/encryption", nil, &out)
	return out, err
}

// SetBackupTargetEncryption calls PUT /api/v1/backup-targets/{id}/encryption (root only).
func (c *Client) SetBackupTargetEncryption(ctx context.Context, id string, enabled bool) (BackupTargetEncryptionResource, error) {
	var out BackupTargetEncryptionResource
	err := c.do(ctx, http.MethodPut, backupTargetPath(id)+"/encryption", map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// SetBackupTargetIncrementalVolumes calls PUT /api/v1/backup-targets/{id}/incremental-volumes.
func (c *Client) SetBackupTargetIncrementalVolumes(ctx context.Context, id string, enabled bool) (BackupTargetResource, error) {
	var out BackupTargetResource
	err := c.do(ctx, http.MethodPut, backupTargetPath(id)+"/incremental-volumes", map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// TestBackupTarget calls POST /api/v1/backup-targets/{id}/test: probes
// the target's stored credentials against its configured bucket, without
// uploading or deleting anything.
func (c *Client) TestBackupTarget(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, backupTargetPath(id)+"/test", nil, nil)
}

// firewallRulesCollectionPath builds /api/v1/firewall-rules, and
// firewallRulePath builds that same path plus /{id}.
func firewallRulesCollectionPath() string {
	return "/api/v1/firewall-rules"
}

func firewallRulePath(id string) string {
	return firewallRulesCollectionPath() + "/" + PathEscape(id)
}

// CreateFirewallRule calls POST /api/v1/firewall-rules.
func (c *Client) CreateFirewallRule(ctx context.Context, req CreateFirewallRuleRequest) (FirewallRuleResource, error) {
	var out FirewallRuleResource
	err := c.do(ctx, http.MethodPost, firewallRulesCollectionPath(), req, &out)
	return out, err
}

// ListFirewallRules calls GET /api/v1/firewall-rules.
func (c *Client) ListFirewallRules(ctx context.Context) ([]FirewallRuleResource, error) {
	var out []FirewallRuleResource
	err := c.do(ctx, http.MethodGet, firewallRulesCollectionPath(), nil, &out)
	return out, err
}

// DeleteFirewallRule calls DELETE /api/v1/firewall-rules/{id}.
func (c *Client) DeleteFirewallRule(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, firewallRulePath(id), nil, nil)
}

// HostFirewallStatus calls GET /api/v1/firewall/host.
func (c *Client) HostFirewallStatus(ctx context.Context) (HostFirewallResource, error) {
	var out HostFirewallResource
	err := c.do(ctx, http.MethodGet, "/api/v1/firewall/host", nil, &out)
	return out, err
}

// SetHostFirewall calls POST /api/v1/firewall/host/enable or /disable.
func (c *Client) SetHostFirewall(ctx context.Context, enable bool, dryRun bool) (HostFirewallResource, error) {
	var out HostFirewallResource
	verb := "disable"
	if enable {
		verb = "enable"
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/firewall/host/"+verb, HostFirewallActionRequest{DryRun: dryRun}, &out)
	return out, err
}

// appStreamsCollectionPath builds /api/v1/apps/{name}/streams, and
// appStreamPath builds that same path plus /{id}.
func appStreamsCollectionPath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/streams"
}

func appStreamPath(name, id string) string {
	return appStreamsCollectionPath(name) + "/" + PathEscape(id)
}

// ListAppStreams calls GET /api/v1/apps/{name}/streams.
func (c *Client) ListAppStreams(ctx context.Context, name string) ([]AppStreamResource, error) {
	var out []AppStreamResource
	err := c.do(ctx, http.MethodGet, appStreamsCollectionPath(name), nil, &out)
	return out, err
}

// CreateAppStream calls POST /api/v1/apps/{name}/streams.
func (c *Client) CreateAppStream(ctx context.Context, name string, req CreateAppStreamRequest) (AppStreamResource, error) {
	var out AppStreamResource
	err := c.do(ctx, http.MethodPost, appStreamsCollectionPath(name), req, &out)
	return out, err
}

// DeleteAppStream calls DELETE /api/v1/apps/{name}/streams/{id}.
func (c *Client) DeleteAppStream(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, appStreamPath(name, id), nil, nil)
}

// registryCredentialsCollectionPath builds /api/v1/registry-credentials,
// and registryCredentialPath builds that same path plus /{id}.
func registryCredentialsCollectionPath() string {
	return "/api/v1/registry-credentials"
}

func registryCredentialPath(id string) string {
	return registryCredentialsCollectionPath() + "/" + PathEscape(id)
}

// CreateRegistryCredential calls POST /api/v1/registry-credentials.
func (c *Client) CreateRegistryCredential(ctx context.Context, req CreateRegistryCredentialRequest) (RegistryCredentialResource, error) {
	var out RegistryCredentialResource
	err := c.do(ctx, http.MethodPost, registryCredentialsCollectionPath(), req, &out)
	return out, err
}

// ListRegistryCredentials calls GET /api/v1/registry-credentials.
func (c *Client) ListRegistryCredentials(ctx context.Context) ([]RegistryCredentialResource, error) {
	var out []RegistryCredentialResource
	err := c.do(ctx, http.MethodGet, registryCredentialsCollectionPath(), nil, &out)
	return out, err
}

// GetRegistryCredential calls GET /api/v1/registry-credentials/{id}.
func (c *Client) GetRegistryCredential(ctx context.Context, id string) (RegistryCredentialResource, error) {
	var out RegistryCredentialResource
	err := c.do(ctx, http.MethodGet, registryCredentialPath(id), nil, &out)
	return out, err
}

// UpdateRegistryCredential calls PUT /api/v1/registry-credentials/{id}: a
// full replace of name/registry_host/username, matching
// handleUpdateRegistryCredential's own contract. The password rotates
// only when req carries one.
func (c *Client) UpdateRegistryCredential(ctx context.Context, id string, req UpdateRegistryCredentialRequest) (RegistryCredentialResource, error) {
	var out RegistryCredentialResource
	err := c.do(ctx, http.MethodPut, registryCredentialPath(id), req, &out)
	return out, err
}

// DeleteRegistryCredential calls DELETE /api/v1/registry-credentials/{id}.
func (c *Client) DeleteRegistryCredential(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, registryCredentialPath(id), nil, nil)
}

// TestRegistryCredential calls POST
// /api/v1/registry-credentials/{id}/test: authenticates the credential's
// stored username/password against its registry host, without pulling
// anything.
func (c *Client) TestRegistryCredential(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, registryCredentialPath(id)+"/test", nil, nil)
}

// RefreshRegistryCredential calls POST /api/v1/registry-credentials/{id}/refresh.
func (c *Client) RefreshRegistryCredential(ctx context.Context, id string) (RegistryCredentialResource, error) {
	var out RegistryCredentialResource
	err := c.do(ctx, http.MethodPost, registryCredentialPath(id)+"/refresh", nil, &out)
	return out, err
}

// ListRegistryCredentialRepositories calls GET
// /api/v1/registry-credentials/{id}/repositories: every repository in
// the external registry this credential authenticates against, the same
// wire shape ListRegistryRepositories uses for the built-in registry.
func (c *Client) ListRegistryCredentialRepositories(ctx context.Context, id string) (RegistryRepositoriesResource, error) {
	var out RegistryRepositoriesResource
	err := c.do(ctx, http.MethodGet, registryCredentialPath(id)+"/repositories", nil, &out)
	return out, err
}

// ListRegistryCredentialTags calls GET
// /api/v1/registry-credentials/{id}/tags?repository=<name>: every tag
// pushed for one repository in the external registry this credential
// authenticates against.
func (c *Client) ListRegistryCredentialTags(ctx context.Context, id, repository string) (RegistryTagsResource, error) {
	q := url.Values{}
	q.Set("repository", repository)
	var out RegistryTagsResource
	err := c.do(ctx, http.MethodGet, registryCredentialPath(id)+"/tags?"+q.Encode(), nil, &out)
	return out, err
}

// networkSharesCollectionPath builds /api/v1/network-shares, and
// networkSharePath builds that same path plus /{id}.
func networkSharesCollectionPath() string {
	return "/api/v1/network-shares"
}

func networkSharePath(id string) string {
	return networkSharesCollectionPath() + "/" + PathEscape(id)
}

// NetworkDiscoverPlan calls GET /api/v1/network-shares/discover: what a scan would cover.
func (c *Client) NetworkDiscoverPlan(ctx context.Context) (NetworkDiscoverResource, error) {
	var out NetworkDiscoverResource
	err := c.do(ctx, http.MethodGet, networkSharesCollectionPath()+"/discover", nil, &out)
	return out, err
}

// DiscoverNetworkHosts calls POST /api/v1/network-shares/discover: one scan of the server's private subnets.
func (c *Client) DiscoverNetworkHosts(ctx context.Context) (NetworkDiscoverResource, error) {
	var out NetworkDiscoverResource
	err := c.do(ctx, http.MethodPost, networkSharesCollectionPath()+"/discover", nil, &out)
	return out, err
}

// CreateNetworkShare calls POST /api/v1/network-shares.
func (c *Client) CreateNetworkShare(ctx context.Context, req CreateNetworkShareRequest) (NetworkShareResource, error) {
	var out NetworkShareResource
	err := c.do(ctx, http.MethodPost, networkSharesCollectionPath(), req, &out)
	return out, err
}

// ListNetworkShares calls GET /api/v1/network-shares.
func (c *Client) ListNetworkShares(ctx context.Context) ([]NetworkShareResource, error) {
	var out []NetworkShareResource
	err := c.do(ctx, http.MethodGet, networkSharesCollectionPath(), nil, &out)
	return out, err
}

// GetNetworkShare calls GET /api/v1/network-shares/{id}.
func (c *Client) GetNetworkShare(ctx context.Context, id string) (NetworkShareResource, error) {
	var out NetworkShareResource
	err := c.do(ctx, http.MethodGet, networkSharePath(id), nil, &out)
	return out, err
}

// UpdateNetworkShare calls PUT /api/v1/network-shares/{id}: a full
// replace of name/protocol/host/remote_path/mount_options/username. A
// blank Password in req keeps the share's existing stored password.
func (c *Client) UpdateNetworkShare(ctx context.Context, id string, req UpdateNetworkShareRequest) (NetworkShareResource, error) {
	var out NetworkShareResource
	err := c.do(ctx, http.MethodPut, networkSharePath(id), req, &out)
	return out, err
}

// DeleteNetworkShare calls DELETE /api/v1/network-shares/{id}.
func (c *Client) DeleteNetworkShare(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, networkSharePath(id), nil, nil)
}

// TestNetworkShare calls POST /api/v1/network-shares/{id}/test. mounted is
// true when the control plane really mounted the share, false when it could
// only check that the host answers.
func (c *Client) TestNetworkShare(ctx context.Context, id string) (mounted bool, err error) {
	var out struct {
		Mounted bool `json:"mounted"`
	}
	err = c.do(ctx, http.MethodPost, networkSharePath(id)+"/test", nil, &out)
	return out.Mounted, err
}

// GetNetworkTopology calls GET /api/v1/network/topology: a read-only,
// whole-mesh summary of nodes, apps, databases, load balancers, and
// app-to-database connections.
func (c *Client) GetNetworkTopology(ctx context.Context) (NetworkTopologyResource, error) {
	var out NetworkTopologyResource
	err := c.do(ctx, http.MethodGet, "/api/v1/network/topology", nil, &out)
	return out, err
}

// GetNetworkProxyStatus calls GET /api/v1/network/proxy: per-domain
// reachability (does this control plane's own ingress reach the app
// behind it) plus certificate status, the Traffic dashboard page's own
// data source.
func (c *Client) GetNetworkProxyStatus(ctx context.Context) (NetworkProxyResource, error) {
	var out NetworkProxyResource
	err := c.do(ctx, http.MethodGet, "/api/v1/network/proxy", nil, &out)
	return out, err
}

// GetProjectTopology calls GET /api/v1/projects/{id}/topology: a
// diagram-ready graph of one project's apps, databases, and shared
// volumes.
func (c *Client) GetProjectTopology(ctx context.Context, id string) (ProjectTopologyResource, error) {
	var out ProjectTopologyResource
	err := c.do(ctx, http.MethodGet, "/api/v1/projects/"+PathEscape(id)+"/topology", nil, &out)
	return out, err
}

// CreateNotificationChannel calls POST /api/v1/notification-channels.
func (c *Client) CreateNotificationChannel(ctx context.Context, req CreateNotificationChannelRequest) (NotificationChannelResource, error) {
	var out NotificationChannelResource
	err := c.do(ctx, http.MethodPost, "/api/v1/notification-channels", req, &out)
	return out, err
}

// UpdateNotificationChannel calls PUT
// /api/v1/notification-channels/{id}: a full replace of the channel's
// configuration.
func (c *Client) UpdateNotificationChannel(ctx context.Context, id string, req UpdateNotificationChannelRequest) (NotificationChannelResource, error) {
	var out NotificationChannelResource
	err := c.do(ctx, http.MethodPut, "/api/v1/notification-channels/"+PathEscape(id), req, &out)
	return out, err
}

// ListNotificationChannels calls GET /api/v1/notification-channels.
func (c *Client) ListNotificationChannels(ctx context.Context) ([]NotificationChannelResource, error) {
	var out []NotificationChannelResource
	err := c.do(ctx, http.MethodGet, "/api/v1/notification-channels", nil, &out)
	return out, err
}

// DeleteNotificationChannel calls DELETE
// /api/v1/notification-channels/{id}.
func (c *Client) DeleteNotificationChannel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/notification-channels/"+PathEscape(id), nil, nil)
}

// TestNotificationChannel calls POST
// /api/v1/notification-channels/test: fires a real test message via
// kind/notifyURL without requiring the channel to exist yet.
func (c *Client) TestNotificationChannel(ctx context.Context, kind, notifyURL string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/notification-channels/test", TestNotificationChannelRequest{Kind: kind, NotifyURL: notifyURL}, nil)
}

// TestExistingNotificationChannel calls POST
// /api/v1/notification-channels/{id}/test: the same real send, against
// an already-saved channel's own kind/notify_url.
func (c *Client) TestExistingNotificationChannel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/notification-channels/"+PathEscape(id)+"/test", nil, nil)
}

// ListNotificationDeliveries calls GET
// /api/v1/notification-channels/{id}/deliveries: this channel's send
// history, newest first, up to limit rows (0 leaves the server's own
// default in place).
func (c *Client) ListNotificationDeliveries(ctx context.Context, id string, limit int) ([]NotificationDeliveryResource, error) {
	path := "/api/v1/notification-channels/" + PathEscape(id) + "/deliveries"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out []NotificationDeliveryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ListPushSubscriptions calls GET /api/v1/settings/push-subscriptions:
// every browser the caller's own account has registered for the
// "webpush" notification-channel kind.
func (c *Client) ListPushSubscriptions(ctx context.Context) ([]PushSubscriptionResource, error) {
	var out []PushSubscriptionResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/push-subscriptions", nil, &out)
	return out, err
}

// DeletePushSubscription calls DELETE
// /api/v1/settings/push-subscriptions/{id}: revokes one registered
// browser.
func (c *Client) DeletePushSubscription(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/settings/push-subscriptions/"+PathEscape(id), nil, nil)
}

// GetLogDrain calls GET /api/v1/apps/{name}/log-drain: the app's
// currently configured external log-forwarding sink. Returns *APIError
// with StatusCode 404 (via errors.As) if the app doesn't exist or has no
// drain configured, the same two-404-cases-in-one shape that route's own
// doc comment describes.
func (c *Client) GetLogDrain(ctx context.Context, name string) (LogDrainResource, error) {
	var out LogDrainResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/log-drain", nil, &out)
	return out, err
}

// SetLogDrain calls PUT /api/v1/apps/{name}/log-drain.
func (c *Client) SetLogDrain(ctx context.Context, name string, req SetLogDrainRequest) (LogDrainResource, error) {
	var out LogDrainResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/log-drain", req, &out)
	return out, err
}

// UpdateLogDrain changes only the given fields of a log drain (SetLogDrainRequest JSON names).
func (c *Client) UpdateLogDrain(ctx context.Context, name string, fields map[string]any) (LogDrainResource, error) {
	var out LogDrainResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/log-drain?keep_unset=true", fields, &out)
	return out, err
}

// ClearLogDrain calls DELETE /api/v1/apps/{name}/log-drain. No response
// body (204 on success), matching SetSecret's own "no body beyond the
// status" shape above.
func (c *Client) ClearLogDrain(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/log-drain", nil, nil)
}

// scheduledTasksCollectionPath builds
// /api/v1/apps/{name}/scheduled-tasks, and scheduledTaskPath builds that
// same path plus /{id}: shared by every scheduled-task method below so
// the "/scheduled-tasks" segment exists in exactly one place.
func scheduledTasksCollectionPath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/scheduled-tasks"
}

func scheduledTaskPath(name, id string) string {
	return scheduledTasksCollectionPath(name) + "/" + PathEscape(id)
}

// CreateScheduledTask calls POST /api/v1/apps/{name}/scheduled-tasks.
func (c *Client) CreateScheduledTask(ctx context.Context, name string, req ScheduledTaskRequest) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPost, scheduledTasksCollectionPath(name), req, &out)
	return out, err
}

// ListScheduledTasks calls GET /api/v1/apps/{name}/scheduled-tasks.
func (c *Client) ListScheduledTasks(ctx context.Context, name string) ([]ScheduledTaskResource, error) {
	var out []ScheduledTaskResource
	err := c.do(ctx, http.MethodGet, scheduledTasksCollectionPath(name), nil, &out)
	return out, err
}

// GetScheduledTask calls GET /api/v1/apps/{name}/scheduled-tasks/{id}.
func (c *Client) GetScheduledTask(ctx context.Context, name, id string) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodGet, scheduledTaskPath(name, id), nil, &out)
	return out, err
}

// UpdateScheduledTask calls PUT /api/v1/apps/{name}/scheduled-tasks/{id}:
// a full replace of Command/Schedule/Enabled, not a partial patch,
// matching handleUpdateScheduledTask's own contract.
func (c *Client) UpdateScheduledTask(ctx context.Context, name, id string, req ScheduledTaskRequest) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPut, scheduledTaskPath(name, id), req, &out)
	return out, err
}

// DeleteScheduledTask calls DELETE
// /api/v1/apps/{name}/scheduled-tasks/{id}.
func (c *Client) DeleteScheduledTask(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, scheduledTaskPath(name, id), nil, nil)
}

// RunScheduledTask calls POST
// /api/v1/apps/{name}/scheduled-tasks/{id}/run: triggers an immediate
// run and returns as soon as it starts, not once the command finishes.
func (c *Client) RunScheduledTask(ctx context.Context, name, id string) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPost, scheduledTaskPath(name, id)+"/run", nil, &out)
	return out, err
}

// featureFlagsCollectionPath builds /api/v1/apps/{name}/flags, and
// featureFlagPath builds that same path plus /{id}: shared by every
// feature-flag CRUD method below, the same "one place for the segment"
// reasoning scheduledTasksCollectionPath's own doc comment gives.
func featureFlagsCollectionPath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/flags"
}

func featureFlagPath(name, id string) string {
	return featureFlagsCollectionPath(name) + "/" + PathEscape(id)
}

// CreateFeatureFlag calls POST /api/v1/apps/{name}/flags.
func (c *Client) CreateFeatureFlag(ctx context.Context, name string, req FeatureFlagRequest) (FeatureFlagResource, error) {
	var out FeatureFlagResource
	err := c.do(ctx, http.MethodPost, featureFlagsCollectionPath(name), req, &out)
	return out, err
}

// ListFeatureFlags calls GET /api/v1/apps/{name}/flags.
func (c *Client) ListFeatureFlags(ctx context.Context, name string) ([]FeatureFlagResource, error) {
	var out []FeatureFlagResource
	err := c.do(ctx, http.MethodGet, featureFlagsCollectionPath(name), nil, &out)
	return out, err
}

// GetFeatureFlag calls GET /api/v1/apps/{name}/flags/{id}.
func (c *Client) GetFeatureFlag(ctx context.Context, name, id string) (FeatureFlagResource, error) {
	var out FeatureFlagResource
	err := c.do(ctx, http.MethodGet, featureFlagPath(name, id), nil, &out)
	return out, err
}

// UpdateFeatureFlag calls PUT /api/v1/apps/{name}/flags/{id}: a full
// replace of Name/Description/Enabled/RolloutPercentage, not a partial
// patch, matching handleUpdateFeatureFlag's own contract. Key is never
// updated once created.
func (c *Client) UpdateFeatureFlag(ctx context.Context, name, id string, req FeatureFlagRequest) (FeatureFlagResource, error) {
	var out FeatureFlagResource
	err := c.do(ctx, http.MethodPut, featureFlagPath(name, id), req, &out)
	return out, err
}

// DeleteFeatureFlag calls DELETE /api/v1/apps/{name}/flags/{id}.
func (c *Client) DeleteFeatureFlag(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, featureFlagPath(name, id), nil, nil)
}

// EvaluateFeatureFlag calls GET /api/v1/flags/evaluate/{key}, optionally
// with an identifier query param for consistent percentage-rollout
// bucketing. Flat, not nested under an app: see
// internal/api/feature_flags.go's own handleEvaluateFeatureFlag doc
// comment for why.
func (c *Client) EvaluateFeatureFlag(ctx context.Context, key, identifier string) (EvaluateFlagResource, error) {
	path := "/api/v1/flags/evaluate/" + PathEscape(key)
	if identifier != "" {
		path += "?identifier=" + url.QueryEscape(identifier)
	}
	var out EvaluateFlagResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func organizationsCollectionPath() string {
	return "/api/v1/organizations"
}

func organizationPath(id string) string {
	return organizationsCollectionPath() + "/" + PathEscape(id)
}

// CreateOrganization calls POST /api/v1/organizations.
func (c *Client) CreateOrganization(ctx context.Context, req CreateOrganizationRequest) (OrganizationResource, error) {
	var out OrganizationResource
	err := c.do(ctx, http.MethodPost, organizationsCollectionPath(), req, &out)
	return out, err
}

// ListOrganizations calls GET /api/v1/organizations.
func (c *Client) ListOrganizations(ctx context.Context) ([]OrganizationResource, error) {
	var out []OrganizationResource
	err := c.do(ctx, http.MethodGet, organizationsCollectionPath(), nil, &out)
	return out, err
}

// GetOrganization calls GET /api/v1/organizations/{id}.
func (c *Client) GetOrganization(ctx context.Context, id string) (OrganizationResource, error) {
	var out OrganizationResource
	err := c.do(ctx, http.MethodGet, organizationPath(id), nil, &out)
	return out, err
}

// DeleteOrganization calls DELETE /api/v1/organizations/{id}.
func (c *Client) DeleteOrganization(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, organizationPath(id), nil, nil)
}

// DeleteOrganizationCascade calls DELETE with cascade=true: every app and database
// inside is torn down first. A partial result (Status "partial") means the
// organization still exists and repeating the call resumes.
func (c *Client) DeleteOrganizationCascade(ctx context.Context, id string) (CascadeDeleteResult, error) {
	var out CascadeDeleteResult
	err := c.do(ctx, http.MethodDelete, organizationPath(id)+"?cascade=true", nil, &out)
	return out, err
}

func projectsCollectionPath() string {
	return "/api/v1/projects"
}

func projectPath(id string) string {
	return projectsCollectionPath() + "/" + PathEscape(id)
}

// CreateProject calls POST /api/v1/projects.
func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (ProjectResource, error) {
	var out ProjectResource
	err := c.do(ctx, http.MethodPost, projectsCollectionPath(), req, &out)
	return out, err
}

// ListProjects calls GET /api/v1/projects, following every page.
func (c *Client) ListProjects(ctx context.Context) ([]ProjectResource, error) {
	return getAllPages[ProjectResource](ctx, c, projectsCollectionPath())
}

// GetProject calls GET /api/v1/projects/{id}.
func (c *Client) GetProject(ctx context.Context, id string) (ProjectResource, error) {
	var out ProjectResource
	err := c.do(ctx, http.MethodGet, projectPath(id), nil, &out)
	return out, err
}

// RenameProject calls PATCH /api/v1/projects/{id}.
func (c *Client) RenameProject(ctx context.Context, id, name string) (ProjectResource, error) {
	var out ProjectResource
	err := c.do(ctx, http.MethodPatch, projectPath(id), map[string]string{"name": name}, &out)
	return out, err
}

// DeleteProject calls DELETE /api/v1/projects/{id}.
func (c *Client) DeleteProject(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, projectPath(id), nil, nil)
}

// DeleteProjectCascade calls DELETE with cascade=true: every app and database
// inside is torn down first. A partial result (Status "partial") means the
// project still exists and repeating the call resumes.
func (c *Client) DeleteProjectCascade(ctx context.Context, id string) (CascadeDeleteResult, error) {
	var out CascadeDeleteResult
	err := c.do(ctx, http.MethodDelete, projectPath(id)+"?cascade=true", nil, &out)
	return out, err
}

// RestartProject calls POST /api/v1/projects/{id}/restart: force every
// app filed under this project to have its running container recreated
// with no image change (internal/api/project_restart.go's own
// handleRestartProject). No request body; force overrides disruption budgets.
func (c *Client) RestartProject(ctx context.Context, id string, force bool) (ProjectRestartResponse, error) {
	var out ProjectRestartResponse
	path := projectPath(id) + "/restart"
	if force {
		path += "?force=true"
	}
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// GetProjectEnv calls GET /api/v1/projects/{id}/env.
func (c *Client) GetProjectEnv(ctx context.Context, id string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodGet, projectPath(id)+"/env", nil, &out)
	return out, err
}

// SetProjectEnv calls PUT /api/v1/projects/{id}/env: a full replace,
// mirroring PUT /apps/{name}'s own env field semantics.
func (c *Client) SetProjectEnv(ctx context.Context, id string, vars map[string]string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodPut, projectPath(id)+"/env", vars, &out)
	return out, err
}

// StopProject calls POST /api/v1/projects/{id}/stop: suspends every app
// and database filed under the project, mirroring StopApp's own single-
// resource shape at the project scope. force goes past min_available.
func (c *Client) StopProject(ctx context.Context, id string, force bool) (ProjectLifecycleResult, error) {
	var out ProjectLifecycleResult
	path := projectPath(id) + "/stop"
	if force {
		path += "?force=true"
	}
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// StartProject calls POST /api/v1/projects/{id}/start: clears the
// suspended flag StopProject set on every app and database in the
// project.
func (c *Client) StartProject(ctx context.Context, id string) (ProjectLifecycleResult, error) {
	var out ProjectLifecycleResult
	err := c.do(ctx, http.MethodPost, projectPath(id)+"/start", nil, &out)
	return out, err
}

// SetProjectOrganization calls PUT /api/v1/projects/{id}/organization.
// An empty orgID clears the assignment. Returns the updated project.
func (c *Client) SetProjectOrganization(ctx context.Context, projectID, orgID string) (ProjectResource, error) {
	var out ProjectResource
	err := c.do(ctx, http.MethodPut, projectPath(projectID)+"/organization", SetProjectOrganizationRequest{OrgID: orgID}, &out)
	return out, err
}

// PreviewProjectMove calls PUT /api/v1/projects/{id}/organization?dry_run=true.
func (c *Client) PreviewProjectMove(ctx context.Context, projectID, orgID string) (ProjectMovePlan, error) {
	var out ProjectMovePlan
	err := c.do(ctx, http.MethodPut, projectPath(projectID)+"/organization?dry_run=true", SetProjectOrganizationRequest{OrgID: orgID}, &out)
	return out, err
}

// ProjectMovePlan is what a team move would carry and what stops it.
type ProjectMovePlan struct {
	ProjectID    string             `json:"project_id"`
	ProjectName  string             `json:"project_name"`
	FromTeamID   string             `json:"from_team_id"`
	ToTeamID     string             `json:"to_team_id"`
	Apps         []string           `json:"apps"`
	Databases    []string           `json:"databases"`
	Environments []string           `json:"environments"`
	Pipelines    []string           `json:"pipelines"`
	EnvVarKeys   []string           `json:"env_var_keys"`
	Domains      []string           `json:"domains"`
	Blockers     []ProjectMoveIssue `json:"blockers"`
	Warnings     []ProjectMoveIssue `json:"warnings"`
}

// ProjectMoveIssue is one blocker or warning of a team move.
type ProjectMoveIssue struct {
	Code  string   `json:"code"`
	Items []string `json:"items"`
}

// SetProjectDefaultEnvironment calls PUT /api/v1/projects/{id}/default-environment.
func (c *Client) SetProjectDefaultEnvironment(ctx context.Context, projectID, environmentID string) (ProjectResource, error) {
	var out ProjectResource
	body := map[string]string{"environment_id": environmentID}
	err := c.do(ctx, http.MethodPut, projectPath(projectID)+"/default-environment", body, &out)
	return out, err
}

// BackfillDefaultEnvironments calls POST /api/v1/projects/default-environments/backfill.
func (c *Client) BackfillDefaultEnvironments(ctx context.Context, dryRun bool) (BackfillDefaultEnvironmentsResult, error) {
	var out BackfillDefaultEnvironmentsResult
	err := c.do(ctx, http.MethodPost, projectsCollectionPath()+"/default-environments/backfill", map[string]bool{"dry_run": dryRun}, &out)
	return out, err
}

// GetOrganizationEnv calls GET /api/v1/organizations/{id}/env.
func (c *Client) GetOrganizationEnv(ctx context.Context, id string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodGet, organizationPath(id)+"/env", nil, &out)
	return out, err
}

// SetOrganizationEnv calls PUT /api/v1/organizations/{id}/env: a full
// replace, mirroring PUT /apps/{name}'s own env field semantics.
func (c *Client) SetOrganizationEnv(ctx context.Context, id string, vars map[string]string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodPut, organizationPath(id)+"/env", vars, &out)
	return out, err
}

func environmentsCollectionPath(projectID string) string {
	return "/api/v1/projects/" + PathEscape(projectID) + "/environments"
}

func environmentPath(id string) string {
	return "/api/v1/environments/" + PathEscape(id)
}

// CreateEnvironment calls POST /api/v1/projects/{id}/environments.
func (c *Client) CreateEnvironment(ctx context.Context, projectID string, req CreateEnvironmentRequest) (EnvironmentResource, error) {
	var out EnvironmentResource
	err := c.do(ctx, http.MethodPost, environmentsCollectionPath(projectID), req, &out)
	return out, err
}

// ListEnvironments calls GET /api/v1/projects/{id}/environments.
func (c *Client) ListEnvironments(ctx context.Context, projectID string) ([]EnvironmentResource, error) {
	var out []EnvironmentResource
	err := c.do(ctx, http.MethodGet, environmentsCollectionPath(projectID), nil, &out)
	return out, err
}

// CompareEnvironmentEnv calls GET
// /api/v1/projects/{id}/environments/compare?a=...&b=...: each of
// environment a and b's resolved effective env vars, secret values
// always redacted, plus the keys that differ between them.
func (c *Client) CompareEnvironmentEnv(ctx context.Context, projectID, a, b string) (EnvironmentCompareResource, error) {
	path := environmentsCollectionPath(projectID) + "/compare"
	q := url.Values{}
	q.Set("a", a)
	q.Set("b", b)
	path += "?" + q.Encode()

	var out EnvironmentCompareResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// PreviewEnvironmentClone calls GET /api/v1/environments/{id}/clone/preview:
// what cloning id into a new environment named newEnvironmentName would
// most likely create, without applying it or reserving any name.
func (c *Client) PreviewEnvironmentClone(ctx context.Context, id, newEnvironmentName string) (EnvironmentClonePreviewResource, error) {
	path := environmentPath(id) + "/clone/preview"
	q := url.Values{}
	q.Set("new_environment_name", newEnvironmentName)
	path += "?" + q.Encode()

	var out EnvironmentClonePreviewResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// CloneEnvironment calls POST /api/v1/environments/{id}/clone: creates a
// new environment in id's own project plus a real, deployed copy of
// every app tagged with id.
func (c *Client) CloneEnvironment(ctx context.Context, id string, req EnvironmentCloneRequest) (EnvironmentCloneResultResource, error) {
	var out EnvironmentCloneResultResource
	err := c.do(ctx, http.MethodPost, environmentPath(id)+"/clone", req, &out)
	return out, err
}

// UpdateEnvironment calls PATCH /api/v1/environments/{id}.
func (c *Client) UpdateEnvironment(ctx context.Context, id string, req UpdateEnvironmentRequest) (EnvironmentResource, error) {
	var out EnvironmentResource
	err := c.do(ctx, http.MethodPatch, environmentPath(id), req, &out)
	return out, err
}

// DeleteEnvironment calls DELETE /api/v1/environments/{id}.
func (c *Client) DeleteEnvironment(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, environmentPath(id), nil, nil)
}

// DeleteEnvironmentCascade calls DELETE with cascade=true: every app and database
// inside is torn down first. A partial result (Status "partial") means the
// environment still exists and repeating the call resumes.
func (c *Client) DeleteEnvironmentCascade(ctx context.Context, id string) (CascadeDeleteResult, error) {
	var out CascadeDeleteResult
	err := c.do(ctx, http.MethodDelete, environmentPath(id)+"?cascade=true", nil, &out)
	return out, err
}

// GetEnvironmentEnv calls GET /api/v1/environments/{id}/env.
func (c *Client) GetEnvironmentEnv(ctx context.Context, id string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodGet, environmentPath(id)+"/env", nil, &out)
	return out, err
}

// ListPreviewEnvironments calls GET /api/v1/apps/{name}/previews: every
// active pull-request preview for an app.
func (c *Client) ListPreviewEnvironments(ctx context.Context, appName string) ([]PreviewEnvironmentResource, error) {
	var out []PreviewEnvironmentResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/previews", nil, &out)
	return out, err
}

// ImagePreviewRequest names one pull request and what CI built for it: Image for an app with one
// service, Images by service key for an app with several.
type ImagePreviewRequest struct {
	PRNumber int               `json:"pr_number"`
	Image    string            `json:"image,omitempty"`
	Images   map[string]string `json:"images,omitempty"`
	Branch   string            `json:"branch,omitempty"`
	SHA      string            `json:"sha,omitempty"`
}

// CreatePreviewFromImage calls POST /api/v1/apps/{name}/previews to deploy
// CI-built images as one pull request's preview.
func (c *Client) CreatePreviewFromImage(ctx context.Context, appName string, req ImagePreviewRequest) (PreviewEnvironmentResource, error) {
	var out PreviewEnvironmentResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/previews", req, &out)
	return out, err
}

// TeardownPreviewEnvironment calls POST
// /api/v1/apps/{name}/previews/{number}/teardown: the manual safety net
// alongside a pull request's own automatic close-triggered teardown. A
// teardown that left something behind answers 207, which is an error here
// so no caller reports the preview as removed.
func (c *Client) TeardownPreviewEnvironment(ctx context.Context, appName string, prNumber int) error {
	path := fmt.Sprintf("/api/v1/apps/%s/previews/%d/teardown", PathEscape(appName), prNumber)
	var reply rawBody
	if err := c.do(ctx, http.MethodPost, path, nil, &reply); err != nil {
		return err
	}
	if msg := strings.TrimSpace(string(reply.data)); strings.HasPrefix(msg, previewTeardownPartial) {
		return &APIError{StatusCode: http.StatusMultiStatus, Message: msg}
	}
	return nil
}

// previewTeardownPartial starts the plain text answer of a teardown that is not finished.
const previewTeardownPartial = "preview teardown partially failed"

// SetPreviewEnabled calls PUT /api/v1/apps/{name}/preview-settings,
// touching only the enabled toggle: post_pr_comments, if previously set,
// is left unchanged (SetPreviewSettingsRequest's own doc comment).
func (c *Client) SetPreviewEnabled(ctx context.Context, appName string, enabled bool) (PreviewSettingsResource, error) {
	var out PreviewSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/preview-settings", SetPreviewSettingsRequest{Enabled: &enabled}, &out)
	return out, err
}

// SetPreviewPostPRComments calls PUT /api/v1/apps/{name}/preview-settings,
// touching only the post_pr_comments toggle: enabled, if previously set,
// is left unchanged.
func (c *Client) SetPreviewPostPRComments(ctx context.Context, appName string, enabled bool) (PreviewSettingsResource, error) {
	var out PreviewSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/preview-settings", SetPreviewSettingsRequest{PostPRComments: &enabled}, &out)
	return out, err
}

// SetPRCommentCommands calls PUT /api/v1/apps/{name}/preview-settings with
// only the pull request comment command toggles; a nil pointer leaves that
// toggle unchanged.
func (c *Client) SetPRCommentCommands(ctx context.Context, appName string, commands, forks *bool) (PreviewSettingsResource, error) {
	var out PreviewSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/preview-settings", SetPreviewSettingsRequest{PRCommentCommands: commands, PRCommentCommandsForks: forks}, &out)
	return out, err
}

// GetAutoRollback calls GET /api/v1/apps/{name}/auto-rollback: whether
// appName rolls itself back automatically the next time a crashloop
// alert rule fires for it.
func (c *Client) GetAutoRollback(ctx context.Context, appName string) (AutoRollbackSettingResource, error) {
	var out AutoRollbackSettingResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/auto-rollback", nil, &out)
	return out, err
}

// SetAutoRollback calls PUT /api/v1/apps/{name}/auto-rollback, opting
// appName into (or out of) automatic rollback on a crashloop. Off by
// default.
func (c *Client) SetAutoRollback(ctx context.Context, appName string, enabled bool) (AutoRollbackSettingResource, error) {
	var out AutoRollbackSettingResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/auto-rollback", SetAutoRollbackRequest{Enabled: enabled}, &out)
	return out, err
}

// GetAutoRollbackSLOBurn calls GET /api/v1/apps/{name}/auto-rollback-slo-burn:
// which mode appName reacts in the next time a kind=slo_burn alert rule
// fires for it.
func (c *Client) GetAutoRollbackSLOBurn(ctx context.Context, appName string) (AutoRollbackSLOBurnSettingResource, error) {
	var out AutoRollbackSLOBurnSettingResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/auto-rollback-slo-burn", nil, &out)
	return out, err
}

// SetAutoRollbackSLOBurn calls PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn, setting appName's mode for
// automatic rollback on an SLO burn-rate alert. mode is one of "off",
// "auto", "dry_run", "pause_for_human"; "off" by default.
func (c *Client) SetAutoRollbackSLOBurn(ctx context.Context, appName, mode string) (AutoRollbackSLOBurnSettingResource, error) {
	var out AutoRollbackSLOBurnSettingResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/auto-rollback-slo-burn", SetAutoRollbackSLOBurnRequest{Mode: mode}, &out)
	return out, err
}

// CancelDeploy calls POST /api/v1/apps/{name}/deploys/{deployId}/cancel and
// returns the attempt as it is after the cancel.
func (c *Client) CancelDeploy(ctx context.Context, appName, deployID string) (DeployAttemptResource, error) {
	var out DeployAttemptResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/cancel", nil, &out)
	return out, err
}

// PinDeploy calls PUT /api/v1/apps/{name}/deploys/{deployId}/pin.
func (c *Client) PinDeploy(ctx context.Context, appName, deployID string) (DeployAttemptResource, error) {
	var out DeployAttemptResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/pin", nil, &out)
	return out, err
}

// UnpinDeploy calls DELETE /api/v1/apps/{name}/deploys/{deployId}/pin.
func (c *Client) UnpinDeploy(ctx context.Context, appName, deployID string) (DeployAttemptResource, error) {
	var out DeployAttemptResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/pin", nil, &out)
	return out, err
}

// RollbackToDeploy calls POST /api/v1/apps/{name}/deploys/{deployId}/rollback:
// redeploys the content that past deploy recorded, pinned by digest.
func (c *Client) RollbackToDeploy(ctx context.Context, appName, deployID string, req RollbackToRequest) (DeployTriggerResult, error) {
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/rollback", req, &out)
	return out, err
}

// GetCancelSuperseded calls GET /api/v1/apps/{name}/cancel-superseded.
func (c *Client) GetCancelSuperseded(ctx context.Context, appName string) (CancelSupersededResource, error) {
	var out CancelSupersededResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/cancel-superseded", nil, &out)
	return out, err
}

// SetCancelSuperseded calls PUT /api/v1/apps/{name}/cancel-superseded.
func (c *Client) SetCancelSuperseded(ctx context.Context, appName string, enabled bool) (CancelSupersededResource, error) {
	var out CancelSupersededResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/cancel-superseded", CancelSupersededResource{Enabled: enabled}, &out)
	return out, err
}

// GetExecAccess calls GET /api/v1/apps/{name}/exec-access: whether
// appName's shell/exec routes (POST .../exec, GET .../terminal) are even
// attempted, regardless of the caller's own IAM abilities. On by
// default.
func (c *Client) GetExecAccess(ctx context.Context, appName string) (ExecAccessResource, error) {
	var out ExecAccessResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(appName)+"/exec-access", nil, &out)
	return out, err
}

// SetExecAccess calls PUT /api/v1/apps/{name}/exec-access, opting appName
// into (or out of) shell/exec access.
func (c *Client) SetExecAccess(ctx context.Context, appName string, enabled bool) (ExecAccessResource, error) {
	var out ExecAccessResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/exec-access", SetExecAccessRequest{Enabled: enabled}, &out)
	return out, err
}

// SweepPreviewEnvironments calls POST /api/v1/previews/sweep: the manual
// trigger for the TTL fallback that tears down any preview environment
// whose pull-request-closed webhook never arrived, cross-app.
func (c *Client) SweepPreviewEnvironments(ctx context.Context) (SweepPreviewEnvironmentsResult, error) {
	var out SweepPreviewEnvironmentsResult
	err := c.do(ctx, http.MethodPost, "/api/v1/previews/sweep", nil, &out)
	return out, err
}

// SetEnvironmentEnv calls PUT /api/v1/environments/{id}/env: a full
// replace, mirroring PUT /apps/{name}'s own env field semantics.
func (c *Client) SetEnvironmentEnv(ctx context.Context, id string, vars map[string]string) (map[string]string, error) {
	var out map[string]string
	err := c.do(ctx, http.MethodPut, environmentPath(id)+"/env", vars, &out)
	return out, err
}

// sharedEnvBasePath maps scope ("project", "organization", or
// "environment") to that resource's own path helper, so
// ListSharedEnvAll/ListSharedEnvSecretKeys/SetSharedEnvSecret/
// DeleteSharedEnvSecret below can stay generic over all three tiers
// instead of three near-identical copies each.
func sharedEnvBasePath(scope, id string) (string, error) {
	switch scope {
	case "project":
		return projectPath(id), nil
	case "organization":
		return organizationPath(id), nil
	case "environment":
		return environmentPath(id), nil
	default:
		return "", fmt.Errorf("apiclient: unknown shared env scope %q, want project, organization, or environment", scope)
	}
}

// ListSharedEnvAll calls GET /api/v1/{scope}s/{id}/env/all: every shared
// env var at that tier, plain and secret-marked alike.
func (c *Client) ListSharedEnvAll(ctx context.Context, scope, id string) ([]SharedEnvVarResource, error) {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return nil, err
	}
	var out []SharedEnvVarResource
	err = c.do(ctx, http.MethodGet, path+"/env/all", nil, &out)
	return out, err
}

// ListSharedEnvSecretKeys calls GET /api/v1/{scope}s/{id}/env/secrets:
// every secret-marked shared env var key at that tier, never a value.
func (c *Client) ListSharedEnvSecretKeys(ctx context.Context, scope, id string) ([]string, error) {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return nil, err
	}
	var out []string
	err = c.do(ctx, http.MethodGet, path+"/env/secrets", nil, &out)
	return out, err
}

// SetSharedEnvSecret calls PUT /api/v1/{scope}s/{id}/env/secrets/{key}:
// encrypts value and marks key secret. No response body beyond the
// status, matching SetSecret's own "never echo a value back" rule.
func (c *Client) SetSharedEnvSecret(ctx context.Context, scope, id, key, value string) error {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, path+"/env/secrets/"+PathEscape(key), SetSharedEnvSecretRequest{Value: value}, nil)
}

// DeleteSharedEnvSecret calls DELETE
// /api/v1/{scope}s/{id}/env/secrets/{key}.
func (c *Client) DeleteSharedEnvSecret(ctx context.Context, scope, id, key string) error {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, path+"/env/secrets/"+PathEscape(key), nil, nil)
}

// SharedEnvUsage calls GET /api/v1/{scope}s/{id}/env/usage; key narrows it to one.
func (c *Client) SharedEnvUsage(ctx context.Context, scope, id, key string) ([]SharedEnvKeyUsage, error) {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return nil, err
	}
	path += "/env/usage"
	if key != "" {
		path += "?key=" + url.QueryEscape(key)
	}
	var out []SharedEnvKeyUsage
	err = c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ForceDeleteSharedEnvSecret deletes a secret shared var even when apps still inherit it.
func (c *Client) ForceDeleteSharedEnvSecret(ctx context.Context, scope, id, key string) error {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, path+"/env/secrets/"+PathEscape(key)+"?force=true", nil, nil)
}

// ForceSetSharedEnv replaces a scope's plain shared vars even when a removed key is still inherited.
func (c *Client) ForceSetSharedEnv(ctx context.Context, scope, id string, vars map[string]string) (map[string]string, error) {
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return nil, err
	}
	var out map[string]string
	err = c.do(ctx, http.MethodPut, path+"/env?force=true", vars, &out)
	return out, err
}

// RotateSharedEnvSecret calls POST /api/v1/{scope}s/{id}/env/secrets/{key}/rotate:
// writes a new value (value, or a generated one when empty) and restarts the
// consuming apps. No value is returned.
func (c *Client) RotateSharedEnvSecret(ctx context.Context, scope, id, key, value string) (SharedRotationResult, error) {
	var out SharedRotationResult
	path, err := sharedEnvBasePath(scope, id)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodPost, path+"/env/secrets/"+PathEscape(key)+"/rotate", SetSharedEnvSecretRequest{Value: value}, &out)
	return out, err
}

// SharedRotationResult mirrors the parts of internal/api's sharedRotationResource a caller acts on.
type SharedRotationResult struct {
	State          string   `json:"state"`
	HeldApps       []string `json:"held_apps,omitempty"`
	HeldAppsHidden int      `json:"held_apps_hidden,omitempty"`
	RestartsOnly   bool     `json:"restarts_only,omitempty"`
	Note           string   `json:"note,omitempty"`
}

// SetAppEnvironment calls PUT /api/v1/apps/{name}/environment. An empty
// environmentID clears the assignment. Returns the updated app, or only
// PendingApproval when the move waits for one.
func (c *Client) SetAppEnvironment(ctx context.Context, name, environmentID string) (DeployTriggerResult, error) {
	return c.SetAppEnvironmentConfirmed(ctx, name, environmentID, false)
}

// SetAppEnvironmentConfirmed is SetAppEnvironment with the protected-environment confirmation sent along.
func (c *Client) SetAppEnvironmentConfirmed(ctx context.Context, name, environmentID string, confirm bool) (DeployTriggerResult, error) {
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/environment", SetAppEnvironmentRequest{EnvironmentID: environmentID, Confirm: confirm}, &out)
	return out, err
}

// SetAppProject calls PUT /api/v1/apps/{name}/project. An empty
// projectID clears the assignment. Returns the updated app.
func (c *Client) SetAppProject(ctx context.Context, name, projectID string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/project", SetAppProjectRequest{ProjectID: projectID}, &out)
	return out, err
}

// SetAppNode calls PUT /api/v1/apps/{name}/node: an instant placement
// change (internal/api's handleSetAppNode), no volumes involved. An empty
// nodeID moves the app back to the control plane's own local node. Returns
// the updated app. See MoveAppWithVolumes for the same move, taking the
// app's named volumes along with it.
func (c *Client) SetAppNode(ctx context.Context, name, nodeID string) (AppResource, error) {
	var out AppResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/node", SetAppNodeRequest{NodeID: nodeID}, &out)
	return out, err
}

// MoveAppWithVolumes calls POST /api/v1/apps/{name}/move-with-volumes: the
// same placement change SetAppNode makes, plus archiving and restoring
// every one of the app's named Docker volumes onto the destination node
// (internal/api's handleMoveAppWithVolumes). Always returns an
// AppVolumeMoveResource: check its Status field, not the status code
// alone, to tell "already done" (an app with no volumes, or already on
// nodeID) from "still running" (real volumes to copy: poll
// GetAppVolumeMove with the returned ID until Status is no longer
// "running"). An empty nodeID moves the app back to the control plane's
// own local node.
func (c *Client) MoveAppWithVolumes(ctx context.Context, name, nodeID string) (AppVolumeMoveResource, error) {
	var out AppVolumeMoveResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/move-with-volumes", MoveAppWithVolumesRequest{NodeID: nodeID}, &out)
	return out, err
}

// appVolumeMovesPath builds /api/v1/apps/{name}/moves, shared by
// ListAppVolumeMoves and GetAppVolumeMove below.
func appVolumeMovesPath(name string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/moves"
}

// ListAppVolumeMoves calls GET /api/v1/apps/{name}/moves: every
// "move with volumes" attempt for name, newest first.
func (c *Client) ListAppVolumeMoves(ctx context.Context, name string) ([]AppVolumeMoveResource, error) {
	var out []AppVolumeMoveResource
	err := c.do(ctx, http.MethodGet, appVolumeMovesPath(name), nil, &out)
	return out, err
}

// GetAppVolumeMove calls GET /api/v1/apps/{name}/moves/{id}: what a caller
// polls while MoveAppWithVolumes' own returned Status is still "running".
func (c *Client) GetAppVolumeMove(ctx context.Context, name, id string) (AppVolumeMoveResource, error) {
	var out AppVolumeMoveResource
	err := c.do(ctx, http.MethodGet, appVolumeMovesPath(name)+"/"+PathEscape(id), nil, &out)
	return out, err
}

// SetDatabaseProject calls PUT /api/v1/databases/{name}/project. An
// empty projectID clears the assignment. Returns the updated database.
func (c *Client) SetDatabaseProject(ctx context.Context, name, projectID string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/project", SetDatabaseProjectRequest{ProjectID: projectID}, &out)
	return out, err
}

// SetDatabaseNode calls PUT /api/v1/databases/{name}/node
// (internal/api/databases.go's handleSetDatabaseNode), the database
// counterpart to SetAppNode: an empty nodeID moves the database back to
// this control plane's own local node. Reuses SetAppNodeRequest, an
// identical {node_id} body shape on both routes.
func (c *Client) SetDatabaseNode(ctx context.Context, name, nodeID string) (DatabaseResource, error) {
	var out DatabaseResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/node", SetAppNodeRequest{NodeID: nodeID}, &out)
	return out, err
}

func nodesCollectionPath() string {
	return "/api/v1/nodes"
}

func nodePath(id string) string {
	return nodesCollectionPath() + "/" + PathEscape(id)
}

// ListNodes calls GET /api/v1/nodes.
func (c *Client) ListNodes(ctx context.Context) ([]NodeResource, error) {
	var out []NodeResource
	err := c.do(ctx, http.MethodGet, nodesCollectionPath(), nil, &out)
	return out, err
}

// GetFleetResourceUsage calls GET /api/v1/nodes/resource-usage
// (internal/api/node_resource_usage.go's handleFleetResourceUsage): the
// latest CPU/memory/disk reading for every node plus a fleet-wide
// rollup, the node-scoped counterpart to ListAppResourceUsage.
func (c *Client) GetFleetResourceUsage(ctx context.Context) (FleetResourceUsageResource, error) {
	var out FleetResourceUsageResource
	err := c.do(ctx, http.MethodGet, nodesCollectionPath()+"/resource-usage", nil, &out)
	return out, err
}

// GetNode calls GET /api/v1/nodes/{id}.
func (c *Client) GetNode(ctx context.Context, id string) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodGet, nodePath(id), nil, &out)
	return out, err
}

// DeleteNode calls DELETE /api/v1/nodes/{id}. Refused with a 409
// (*APIError) while any service or database is still placed on id,
// telling the caller to drain first (handleDeleteNode's own doc comment).
func (c *Client) DeleteNode(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, nodePath(id), nil, nil)
}

// SetNodeWorkloads calls PUT /api/v1/nodes/{id}/workloads: a full
// replace of both workload flags, not a partial patch, matching
// handleSetNodeWorkloads' own contract.
func (c *Client) SetNodeWorkloads(ctx context.Context, id string, req SetNodeWorkloadsRequest) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/workloads", req, &out)
	return out, err
}

// SetNodeFailureDomain calls PUT /api/v1/nodes/{id}/region: updates the node's
// region, provider and zone labels, leaving nil fields unchanged.
func (c *Client) SetNodeFailureDomain(ctx context.Context, id string, req SetNodeFailureDomainRequest) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/region", req, &out)
	return out, err
}

// CreateNodeJoinToken calls POST /api/v1/nodes/join-tokens: mints a
// one-time enrollment token, returned in plaintext exactly once.
func (c *Client) CreateNodeJoinToken(ctx context.Context) (CreateNodeJoinTokenResponse, error) {
	var out CreateNodeJoinTokenResponse
	err := c.do(ctx, http.MethodPost, nodesCollectionPath()+"/join-tokens", nil, &out)
	return out, err
}

// CordonNode calls POST /api/v1/nodes/{id}/cordon: marks id
// unschedulable for new placements without evacuating anything already
// running there.
func (c *Client) CordonNode(ctx context.Context, id string) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/cordon", nil, &out)
	return out, err
}

// UncordonNode calls POST /api/v1/nodes/{id}/uncordon: the inverse of
// CordonNode.
func (c *Client) UncordonNode(ctx context.Context, id string) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/uncordon", nil, &out)
	return out, err
}

// DrainNode calls POST /api/v1/nodes/{id}/drain?target_node_id=: moves
// every service and database placed on id to targetNodeID (empty: the
// local-node sentinel, the server's own default).
func (c *Client) DrainNode(ctx context.Context, id, targetNodeID string) (DrainNodeResponse, error) {
	path := nodePath(id) + "/drain"
	if targetNodeID != "" {
		q := url.Values{}
		q.Set("target_node_id", targetNodeID)
		path += "?" + q.Encode()
	}
	var out DrainNodeResponse
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// GetNodeHealth calls GET /api/v1/nodes/{id}/health: the node health
// controller's stored reconcile conditions, the same ConditionResource
// shape GetDeployStatus returns for an app.
func (c *Client) GetNodeHealth(ctx context.Context, id string) ([]ConditionResource, error) {
	var out []ConditionResource
	err := c.do(ctx, http.MethodGet, nodePath(id)+"/health", nil, &out)
	return out, err
}

// GetNodePatchStatus calls GET /api/v1/nodes/{id}/patch-status: the
// latest OS-patch reading HostPatchCollector wrote for id, or
// Checked == false if it has never checked (unsupported package manager,
// or the collector hasn't run yet).
func (c *Client) GetNodePatchStatus(ctx context.Context, id string) (NodePatchStatusResource, error) {
	var out NodePatchStatusResource
	err := c.do(ctx, http.MethodGet, nodePath(id)+"/patch-status", nil, &out)
	return out, err
}

// GetNodeCapacityForecast calls GET /api/v1/nodes/{id}/capacity-forecast
// (internal/api/node_capacity_forecast.go's
// handleNodeCapacityForecast): a rough "days until full at the current
// trend" projection for id's disk and memory, derived from a
// deterministic linear-trend fit over recent usage history, never from
// an external model. Disk/Memory come back nil when the fitted trend is
// flat or improving, or there isn't enough history yet.
func (c *Client) GetNodeCapacityForecast(ctx context.Context, id string) (NodeCapacityForecastResource, error) {
	var out NodeCapacityForecastResource
	err := c.do(ctx, http.MethodGet, nodePath(id)+"/capacity-forecast", nil, &out)
	return out, err
}

// ListNodeEvents calls GET /api/v1/nodes/{id}/events: the node's recent
// status transitions, newest first. limit <= 0 uses the server default.
func (c *Client) ListNodeEvents(ctx context.Context, id string, limit int) ([]NodeStatusEventResource, error) {
	path := nodePath(id) + "/events"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out []NodeStatusEventResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetMeshStatus calls GET /api/v1/mesh: this node's live WireGuard mesh
// state, every peer it currently knows about, and its own most recent
// key rotation if any. Returns a 501-wrapping error when mesh networking
// is not enabled on the target control plane.
func (c *Client) GetMeshStatus(ctx context.Context) (MeshStatusResource, error) {
	var out MeshStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/mesh", nil, &out)
	return out, err
}

// RotateNodeMeshKey calls POST /api/v1/nodes/{id}/mesh/rotate-key:
// generates a fresh WireGuard keypair for id and makes it live
// immediately. Works for any node currently connected to the target
// control plane, local or remote (internal/api/mesh.go's own doc
// comment).
func (c *Client) RotateNodeMeshKey(ctx context.Context, id string) (RotateKeyResponse, error) {
	var out RotateKeyResponse
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/mesh/rotate-key", nil, &out)
	return out, err
}

// RejoinNodeMesh calls POST /api/v1/nodes/{id}/mesh/rejoin: forces an
// immediate fleet-wide mesh reconcile pass instead of waiting for the
// next scheduled resync. See internal/api/mesh.go's own doc comment: id
// is only used to validate the node exists, the resync itself always
// covers the whole fleet.
func (c *Client) RejoinNodeMesh(ctx context.Context, id string) (RejoinMeshResponse, error) {
	var out RejoinMeshResponse
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/mesh/rejoin", nil, &out)
	return out, err
}

// GetSystemStatus calls GET /api/v1/system/status: this control plane's
// own configured/not-configured signals, including local Docker daemon
// reachability (DockerConnected/DockerError).
func (c *Client) GetSystemStatus(ctx context.Context) (SystemStatusResource, error) {
	var out SystemStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/status", nil, &out)
	return out, err
}

// GetOnboardingState calls GET /api/v1/onboarding: whether the
// first-run onboarding flow has been completed.
func (c *Client) GetOnboardingState(ctx context.Context) (OnboardingStateResource, error) {
	var out OnboardingStateResource
	err := c.do(ctx, http.MethodGet, "/api/v1/onboarding", nil, &out)
	return out, err
}

// GetSystemDoctor calls GET /api/v1/system/doctor: the "levelrail-cli
// doctor" preflight bundle, a superset of GetSystemStatus above.
func (c *Client) GetSystemDoctor(ctx context.Context) (SystemDoctorResource, error) {
	var out SystemDoctorResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/doctor", nil, &out)
	return out, err
}

// GetOpenAPISpec calls GET /api/v1/openapi.json: the route metadata
// behind "levelrail-cli api-docs" and the web dashboard's API explorer.
func (c *Client) GetOpenAPISpec(ctx context.Context) (OpenAPISpecResource, error) {
	var out OpenAPISpecResource
	err := c.do(ctx, http.MethodGet, "/api/v1/openapi.json", nil, &out)
	return out, err
}

// GetPipelineOIDCInfo calls GET /api/v1/pipelines/oidc: whether pipeline
// jobs can mint OIDC tokens on this control plane, and the URLs an
// operator wires into a cloud provider's OIDC trust policy.
func (c *Client) GetPipelineOIDCInfo(ctx context.Context) (PipelineOIDCResource, error) {
	var out PipelineOIDCResource
	err := c.do(ctx, http.MethodGet, "/api/v1/pipelines/oidc", nil, &out)
	return out, err
}

// RotatePipelineOIDCKey calls POST /api/v1/pipelines/oidc/rotate-key.
// retireAfter is a Go duration string (e.g. "1h"); empty uses the
// control plane's default grace period.
func (c *Client) RotatePipelineOIDCKey(ctx context.Context, retireAfter string) (PipelineOIDCRotation, error) {
	var out PipelineOIDCRotation
	body := map[string]string{}
	if retireAfter != "" {
		body["retire_after"] = retireAfter
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/pipelines/oidc/rotate-key", body, &out)
	return out, err
}

// ListContainers calls GET /api/v1/system/containers: every container
// on this node, whether or not Levelrail manages it.
func (c *Client) ListContainers(ctx context.Context) ([]ContainerResource, error) {
	var out []ContainerResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/containers", nil, &out)
	return out, err
}

// PruneSystem calls POST /api/v1/system/prune: removes every stopped
// container, dangling image, and unused volume or build cache the
// reconciler's current desired state doesn't need, fleet-wide.
func (c *Client) PruneSystem(ctx context.Context) (SystemPruneResult, error) {
	var out SystemPruneResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/prune", nil, &out)
	return out, err
}

// PlanSystemPrune lists what PruneSystem would remove and changes nothing.
func (c *Client) PlanSystemPrune(ctx context.Context) (SystemPruneResult, error) {
	var out SystemPruneResult
	err := c.do(ctx, http.MethodGet, "/api/v1/system/prune/plan", nil, &out)
	return out, err
}

// StopOrphanedContainer calls POST /api/v1/system/containers/{name}/stop.
// Server-side re-confirms the container isn't Levelrail-managed (409 if
// it is); use "apps stop" for a managed app instead.
func (c *Client) StopOrphanedContainer(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/system/containers/"+PathEscape(name)+"/stop", nil, nil)
}

// RemoveOrphanedContainer calls POST /api/v1/system/containers/{name}/remove.
func (c *Client) RemoveOrphanedContainer(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/system/containers/"+PathEscape(name)+"/remove", nil, nil)
}

// ClaimOrphanedContainer calls POST /api/v1/system/containers/{name}/claim: the running container
// becomes an external app. Nothing is created or copied.
func (c *Client) ClaimOrphanedContainer(ctx context.Context, name string) (AdoptInPlace, error) {
	var out AdoptInPlace
	err := c.do(ctx, http.MethodPost, "/api/v1/system/containers/"+PathEscape(name)+"/claim", nil, &out)
	return out, err
}

// ListOrphanedVolumes calls GET /api/v1/system/volumes/orphaned: every
// named Docker volume this instance created that current desired state
// no longer references.
func (c *Client) ListOrphanedVolumes(ctx context.Context) ([]OrphanedVolumeResource, error) {
	var out []OrphanedVolumeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/volumes/orphaned", nil, &out)
	return out, err
}

// CleanupOrphanedVolumesOn calls POST /api/v1/system/volumes/orphaned/cleanup: removes exactly the
// named volumes on server nodeID, after the control plane re-confirms each is still orphaned.
func (c *Client) CleanupOrphanedVolumesOn(ctx context.Context, nodeID string, names []string) (CleanupOrphanedVolumesResult, error) {
	var out CleanupOrphanedVolumesResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/volumes/orphaned/cleanup", CleanupOrphanedVolumesRequest{Names: names, NodeID: nodeID}, &out)
	return out, err
}

// ListSystemVolumes calls GET /api/v1/system/volumes: every named volume with owner and mount state.
func (c *Client) ListSystemVolumes(ctx context.Context) ([]SystemVolumeResource, error) {
	var out []SystemVolumeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/volumes", nil, &out)
	return out, err
}

// GetSystemVolume calls GET /api/v1/system/volumes/{name}.
func (c *Client) GetSystemVolume(ctx context.Context, name string) (SystemVolumeResource, error) {
	var out SystemVolumeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/system/volumes/"+PathEscape(name), nil, &out)
	return out, err
}

// DeleteSystemVolume calls DELETE /api/v1/system/volumes/{name}; force sends force=true plus confirm=name.
func (c *Client) DeleteSystemVolume(ctx context.Context, name string, force bool) error {
	path := "/api/v1/system/volumes/" + PathEscape(name)
	if force {
		path += "?force=true&confirm=" + url.QueryEscape(name)
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// StreamDockerEvents calls GET /api/v1/system/docker/events and hands each event to onEvent until ctx ends.
func (c *Client) StreamDockerEvents(ctx context.Context, node, app string, onEvent func(DockerEventResource) error) error {
	q := url.Values{}
	if node != "" {
		q.Set("node", node)
	}
	if app != "" {
		q.Set("app", app)
	}
	path := "/api/v1/system/docker/events"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return streamSSE(ctx, c, http.MethodGet, path, nil, onEvent)
}

// GetUpdates calls GET /api/v1/updates: the running control plane
// version against GitHub's latest published release.
func (c *Client) GetUpdates(ctx context.Context) (UpdatesResource, error) {
	var out UpdatesResource
	err := c.do(ctx, http.MethodGet, "/api/v1/updates", nil, &out)
	return out, err
}

// GetChangelog calls GET /api/v1/changelog: the most recent release
// notes parsed from the control plane's own CHANGELOG.md. limit <= 0
// uses the API's own default page size.
func (c *Client) GetChangelog(ctx context.Context, limit int) (ChangelogResource, error) {
	path := "/api/v1/changelog"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out ChangelogResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RotateMasterKey calls POST /api/v1/system/master-key/rotate: re-wraps
// every stored DEK from the control plane's currently active master key
// to newMasterKey, live, in one atomic step.
func (c *Client) RotateMasterKey(ctx context.Context, newMasterKey string, proof *StepUpProof) (RotateMasterKeyResult, error) {
	var out RotateMasterKeyResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/master-key/rotate", RotateMasterKeyRequest{NewMasterKey: newMasterKey, StepUp: proof}, &out)
	return out, err
}

// RotateMasterKeyDryRun checks readiness for a rotation and changes nothing.
func (c *Client) RotateMasterKeyDryRun(ctx context.Context, newMasterKey string) (MasterKeyDryRunResult, error) {
	var out MasterKeyDryRunResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/master-key/rotate", RotateMasterKeyRequest{NewMasterKey: newMasterKey, DryRun: true}, &out)
	return out, err
}

// GetSecretBinding calls GET /api/v1/system/secrets/binding: how many
// stored secret values still use the legacy unbound format.
func (c *Client) GetSecretBinding(ctx context.Context) (SecretBindingStatus, error) {
	var out SecretBindingStatus
	err := c.do(ctx, http.MethodGet, "/api/v1/system/secrets/binding", nil, &out)
	return out, err
}

// RebindSecrets calls POST /api/v1/system/secrets/rebind: re-encrypts
// every legacy secret value bound to its slot. Safe to repeat.
func (c *Client) RebindSecrets(ctx context.Context) (SecretRebindResult, error) {
	var out SecretRebindResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/secrets/rebind", nil, &out)
	return out, err
}

// ListAlertRules calls GET /api/v1/apps/{name}/alerts: every alert rule
// scoped to name, including disabled ones.
func (c *Client) ListAlertRules(ctx context.Context, name string) ([]AlertRuleResource, error) {
	var out []AlertRuleResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/alerts", nil, &out)
	return out, err
}

// CreateAlertRule calls POST /api/v1/apps/{name}/alerts.
func (c *Client) CreateAlertRule(ctx context.Context, name string, req CreateAlertRuleRequest) (AlertRuleResource, error) {
	var out AlertRuleResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/alerts", req, &out)
	return out, err
}

// UpdateAlertRule calls PUT /api/v1/apps/{name}/alerts/{id}: a full
// replace of the rule's configuration.
func (c *Client) UpdateAlertRule(ctx context.Context, name, id string, req UpdateAlertRuleRequest) (AlertRuleResource, error) {
	var out AlertRuleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/alerts/"+PathEscape(id), req, &out)
	return out, err
}

// PatchAlertRule changes only the given wire fields of a rule; every other stored value is kept.
func (c *Client) PatchAlertRule(ctx context.Context, name, id string, fields map[string]any) (AlertRuleResource, error) {
	var out AlertRuleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/alerts/"+PathEscape(id)+"?keep_unset=true", fields, &out)
	return out, err
}

// DeleteAlertRule calls DELETE /api/v1/apps/{name}/alerts/{id}.
func (c *Client) DeleteAlertRule(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/alerts/"+PathEscape(id), nil, nil)
}

// ListDeployNotifyTargets calls GET /api/v1/apps/{name}/deploy-notify-targets:
// every deploy-outcome notification target scoped to name, including
// disabled ones.
func (c *Client) ListDeployNotifyTargets(ctx context.Context, name string) ([]DeployNotifyTargetResource, error) {
	var out []DeployNotifyTargetResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploy-notify-targets", nil, &out)
	return out, err
}

// CreateDeployNotifyTarget calls POST /api/v1/apps/{name}/deploy-notify-targets.
func (c *Client) CreateDeployNotifyTarget(ctx context.Context, name string, req CreateDeployNotifyTargetRequest) (DeployNotifyTargetResource, error) {
	var out DeployNotifyTargetResource
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/deploy-notify-targets", req, &out)
	return out, err
}

// DeleteDeployNotifyTarget calls DELETE
// /api/v1/apps/{name}/deploy-notify-targets/{id}.
func (c *Client) DeleteDeployNotifyTarget(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/deploy-notify-targets/"+PathEscape(id), nil, nil)
}

// QueryAppMetrics calls GET /api/v1/apps/{name}/metrics?metric=&from=&to=&step=
// (internal/api/metrics.go's handleQueryMetrics). from/to are sent as
// RFC3339; step of zero omits the query param, matching the server's own
// "step<=0 means raw unaggregated samples" contract (telemetry.Aggregate).
func (c *Client) QueryAppMetrics(ctx context.Context, name, metric string, from, to time.Time, step time.Duration) (AppMetricsResource, error) {
	query := url.Values{}
	query.Set("metric", metric)
	query.Set("from", from.UTC().Format(time.RFC3339))
	query.Set("to", to.UTC().Format(time.RFC3339))
	if step > 0 {
		query.Set("step", step.String())
	}
	var out AppMetricsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/metrics?"+query.Encode(), nil, &out)
	return out, err
}

// ListAppResourceUsage calls GET /api/v1/apps/resource-usage
// (internal/api/app_resource_usage.go's handleAppResourceUsage): the
// latest CPU/memory/network reading for every app in one call, for a
// dashboard-wide ranking rather than one QueryAppMetrics call per app.
func (c *Client) ListAppResourceUsage(ctx context.Context) ([]AppResourceUsageResource, error) {
	var out []AppResourceUsageResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/resource-usage", nil, &out)
	return out, err
}

// ListResourceUsageWithDatabases is ListAppResourceUsage plus the caller's databases, with Kind set on every row.
func (c *Client) ListResourceUsageWithDatabases(ctx context.Context) ([]AppResourceUsageResource, error) {
	var out []AppResourceUsageResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/resource-usage?include=databases", nil, &out)
	return out, err
}

// QueryDatabaseMetrics calls GET /api/v1/databases/{name}/metrics?metric=&from=&to=&step=
// (internal/api/database_metrics.go's handleQueryDatabaseMetrics), the
// database-kind counterpart to QueryAppMetrics: same params, same
// response shape, since internal/api's queryResourceMetrics is the
// shared implementation behind both routes server-side.
func (c *Client) QueryDatabaseMetrics(ctx context.Context, name, metric string, from, to time.Time, step time.Duration) (AppMetricsResource, error) {
	query := url.Values{}
	query.Set("metric", metric)
	query.Set("from", from.UTC().Format(time.RFC3339))
	query.Set("to", to.UTC().Format(time.RFC3339))
	if step > 0 {
		query.Set("step", step.String())
	}
	var out AppMetricsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/metrics?"+query.Encode(), nil, &out)
	return out, err
}

// QueryNodeMetrics calls GET /api/v1/nodes/{id}/metrics?metric=&from=&to=&step=
// (internal/api/node_metrics.go's handleQueryNodeMetrics): a sum of
// every service placed on the node for most metrics, or a real
// host-level reading for the rest (disk usage, OS patches available);
// see that handler's own doc comment for exactly which metric names fall
// into each group. The server, not this client, is the authority on
// which metric names are valid.
func (c *Client) QueryNodeMetrics(ctx context.Context, id, metric string, from, to time.Time, step time.Duration) (NodeMetricsResource, error) {
	query := url.Values{}
	query.Set("metric", metric)
	query.Set("from", from.UTC().Format(time.RFC3339))
	query.Set("to", to.UTC().Format(time.RFC3339))
	if step > 0 {
		query.Set("step", step.String())
	}
	var out NodeMetricsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/nodes/"+PathEscape(id)+"/metrics?"+query.Encode(), nil, &out)
	return out, err
}

// StreamLogs calls GET /api/v1/apps/{name}/logs/stream
// (internal/api/live_logs.go's handleLiveLogStream): an SSE connection
// that replays a short recent backfill then tails live output until ctx
// is canceled or the server closes the connection. See streamLogEvents
// for the onEntry contract and transport details shared with
// StreamDeployLog below.
func (c *Client) StreamLogs(ctx context.Context, name string, onEntry func(LogStreamEntry) error) error {
	return c.streamLogEvents(ctx, "/api/v1/apps/"+PathEscape(name)+"/logs/stream", onEntry)
}

// StreamLogsTail is StreamLogs with a backfill of at most tail lines; 0 keeps the server default.
func (c *Client) StreamLogsTail(ctx context.Context, name string, tail int, onEntry func(LogStreamEntry) error) error {
	path := "/api/v1/apps/" + PathEscape(name) + "/logs/stream"
	if tail > 0 {
		path += "?tail=" + strconv.Itoa(tail)
	}
	return c.streamLogEvents(ctx, path, onEntry)
}

// StreamDatabaseLogs calls GET /api/v1/databases/{name}/logs/stream
// (internal/api/database_logs.go's handleLiveDatabaseLogStream), the
// database counterpart to StreamLogs above.
func (c *Client) StreamDatabaseLogs(ctx context.Context, name string, onEntry func(LogStreamEntry) error) error {
	return c.streamLogEvents(ctx, "/api/v1/databases/"+PathEscape(name)+"/logs/stream", onEntry)
}

// StreamDeployLog calls GET /api/v1/apps/{name}/deploys/{deployId}/logs
// (internal/api/deploy_attempts.go's handleDeployLogStream): the same SSE
// connection the dashboard's deploy log page opens, replaying the
// attempt's log so far and then tailing live until the attempt finishes,
// ctx is canceled, or the server closes the connection. Same wire shape
// and same onEntry contract as StreamLogs above, just a different
// endpoint.
func (c *Client) StreamDeployLog(ctx context.Context, name, deployID string, onEntry func(LogStreamEntry) error) error {
	path := "/api/v1/apps/" + PathEscape(name) + "/deploys/" + PathEscape(deployID) + "/logs"
	return c.streamLogEvents(ctx, path, onEntry)
}

// streamLogEvents is StreamLogs and StreamDeployLog's shared SSE-scanning
// implementation: connect, read "data: " lines as they arrive, decode each
// as a LogStreamEntry (both endpoints emit the exact same
// internal/api.sseLogEvent shape), and call onEntry in arrival order. A
// non-nil onEntry return stops the stream early and is returned as-is
// (never wrapped), so a caller can tell "my own callback chose to stop"
// apart from a real transport failure.
//
// Unlike every other Client method, this builds its own *http.Client with
// no timeout rather than reusing c.hc: c.hc's own 15-minute cap
// (NewClient's own doc comment) is sized for one-shot calls, not a tail
// meant to run indefinitely until the caller's own context is canceled
// (e.g. Ctrl+C).
func (c *Client) streamLogEvents(ctx context.Context, path string, onEntry func(LogStreamEntry) error) error {
	// Builders emit lines with their own newline; callers add one more.
	return streamSSE(ctx, c, http.MethodGet, path, nil, func(e LogStreamEntry) error {
		e.Line = strings.TrimRight(e.Line, "\r\n")
		return onEntry(e)
	})
}

// streamSSE decodes each "data: " line as a T and calls onEvent in arrival order.
// Lines that do not decode are skipped; body is JSON-encoded when non-nil.
// above is a bodyless GET), matching do()'s own body-encoding rule.
func streamSSE[T any](ctx context.Context, c *Client, method, path string, body any, onEvent func(T) error) error {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := c.newRequest(ctx, method, path, reqBody)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set(headerContentType, contentTypeJSON)
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	streamClient := &http.Client{Transport: c.hc.Transport}
	start := time.Now()
	resp, err := streamClient.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(method, c.baseURL+path, "", time.Since(start), err)
		return fmt.Errorf("request %s %s: %w", method, c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Traced at headers-received, not stream-end: a tail runs until the
	// caller's context is canceled, so "elapsed" here is connect latency.
	TraceRequest(method, c.baseURL+path, resp.Status, time.Since(start), nil)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeResponse(resp, nil)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			// Comment lines (": connected") and the blank line separating
			// SSE events, neither of which carries a payload.
			continue
		}
		var entry T
		if err := json.Unmarshal([]byte(data), &entry); err != nil {
			continue
		}
		if err := onEvent(entry); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read log stream: %w", err)
	}
	return ctx.Err()
}

// auditLogQuery builds GET /api/v1/audit-log's query string, shared by
// ListAuditLog and DownloadAuditLogCSVPage so the CSV export can't drift
// from the JSON list's own filter params.
func auditLogQuery(opts ListAuditLogOptions) url.Values {
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Before != "" {
		q.Set("before", opts.Before)
	}
	if opts.Path != "" {
		q.Set("path", opts.Path)
	}
	if opts.PathUnder != "" {
		q.Set("path_under", opts.PathUnder)
	}
	if opts.Method != "" {
		q.Set("method", opts.Method)
	}
	if opts.ClientKind != "" {
		q.Set("client_kind", opts.ClientKind)
	}
	if opts.Search != "" {
		q.Set("q", opts.Search)
	}
	if opts.FailedOnly {
		q.Set("status", "failed")
	}
	if opts.Agent != "" {
		q.Set("agent", opts.Agent)
	}
	if opts.AgentID != "" {
		q.Set("agent_id", opts.AgentID)
	}
	if opts.Resource != "" {
		q.Set("resource", opts.Resource)
	}
	if opts.Actions != "" {
		q.Set("actions", opts.Actions)
	}
	for k, v := range map[string]string{"since": opts.Since, "until": opts.Until, "actor": opts.Actor} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q
}

// ListAuditLog calls GET /api/v1/audit-log: every recorded write/
// deploy/root-tier request, newest first, cursor-paginated by
// opts.Before.
func (c *Client) ListAuditLog(ctx context.Context, opts ListAuditLogOptions) ([]AuditLogEntryResource, error) {
	path := "/api/v1/audit-log"
	if enc := auditLogQuery(opts).Encode(); enc != "" {
		path += "?" + enc
	}
	var out []AuditLogEntryResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// DownloadAuditLogCSVPage returns one CSV page and whether further matching rows exist (X-Audit-Truncated).
// It bypasses do() because the CSV body is passed through unmodified, not decoded as JSON.
func (c *Client) DownloadAuditLogCSVPage(ctx context.Context, opts ListAuditLogOptions) ([]byte, bool, error) {
	q := auditLogQuery(opts)
	q.Set("format", "csv")
	path := "/api/v1/audit-log?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call, not attacker-controlled input
	if err != nil {
		return nil, false, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(http.MethodGet, c.baseURL+path, "", time.Since(start), err)
		return nil, false, fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodGet, c.baseURL+path, resp.Status, time.Since(start), nil)

	data, err := httpx.ReadAll(resp.Body, httpx.MaxDownload)
	if err != nil {
		return nil, false, fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	return data, resp.Header.Get("X-Audit-Truncated") == "true", nil
}

// PurgeAuditLog calls POST /api/v1/audit-log/purge: deletes every
// audit_log row older than the control plane's own configured retention
// window right now, instead of waiting for its next periodic sweep.
func (c *Client) PurgeAuditLog(ctx context.Context) (PurgeAuditLogResult, error) {
	var out PurgeAuditLogResult
	err := c.do(ctx, http.MethodPost, "/api/v1/audit-log/purge", nil, &out)
	return out, err
}

// VerifyAuditLogRange verifies the audit hash chain and reports only the [from, to] sequence range (0 is open).
func (c *Client) VerifyAuditLogRange(ctx context.Context, from, to int64) (AuditChainReport, error) {
	var out AuditChainReport
	path := "/api/v1/audit-log/verify"
	q := url.Values{}
	if from > 0 {
		q.Set("from", strconv.FormatInt(from, 10))
	}
	if to > 0 {
		q.Set("to", strconv.FormatInt(to, 10))
	}
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// CheckAuditAnchors calls POST /api/v1/audit-log/anchor-check with exported anchors.
func (c *Client) CheckAuditAnchors(ctx context.Context, anchors []AuditAnchor) (AuditAnchorReport, error) {
	var out AuditAnchorReport
	err := c.do(ctx, http.MethodPost, "/api/v1/audit-log/anchor-check", map[string]any{"anchors": anchors}, &out)
	return out, err
}

// AuditAnchorStatus calls GET /api/v1/audit-log/anchor-status.
func (c *Client) AuditAnchorStatus(ctx context.Context) (AuditAnchorStatus, error) {
	var out AuditAnchorStatus
	err := c.do(ctx, http.MethodGet, "/api/v1/audit-log/anchor-status", nil, &out)
	return out, err
}

// AuditAnchorKey calls GET /api/v1/audit-log/anchor-key.
func (c *Client) AuditAnchorKey(ctx context.Context) (AuditAnchorKey, error) {
	var out AuditAnchorKey
	err := c.do(ctx, http.MethodGet, "/api/v1/audit-log/anchor-key", nil, &out)
	return out, err
}

// DeployAttemptFilter narrows ListDeployAttemptsFiltered; empty fields are ignored.
type DeployAttemptFilter struct {
	Branch string
	Author string
	Commit string
	Status string
	Query  string
	Limit  int
	// Cursor resumes after a previous page's next cursor.
	Cursor string
	// All follows the next cursors until the history ends or the page cap is hit.
	All bool
}

// deployAttemptPageSize is the page size All and ListDeployAttempts request,
// the server's largest.
const deployAttemptPageSize = 200

// deployAttemptMaxPages caps how many pages All follows; APP_CLIENT_DEPLOY_HISTORY_MAX_PAGES overrides it.
func deployAttemptMaxPages() int {
	if n, err := strconv.Atoi(os.Getenv("APP_CLIENT_DEPLOY_HISTORY_MAX_PAGES")); err == nil && n > 0 {
		return n
	}
	return 10
}

// ListDeployAttemptsPage returns one page and the cursor for the next, "" at the end.
func (c *Client) ListDeployAttemptsPage(ctx context.Context, name string, f DeployAttemptFilter) ([]DeployAttemptResource, string, error) {
	q := url.Values{}
	for k, v := range map[string]string{"branch": f.Branch, "author": f.Author, "commit": f.Commit, "status": f.Status, "q": f.Query, "cursor": f.Cursor} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	path := "/api/v1/apps/" + PathEscape(name) + "/deploy-attempts"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out []DeployAttemptResource
	h, err := c.doHeaders(ctx, http.MethodGet, path, nil, &out)
	return out, h.Get("X-Next-Cursor"), err
}

// ListDeployAttemptsFiltered is ListDeployAttempts narrowed server side. It
// returns one page unless f.All is set.
func (c *Client) ListDeployAttemptsFiltered(ctx context.Context, name string, f DeployAttemptFilter) ([]DeployAttemptResource, error) {
	if !f.All {
		out, _, err := c.ListDeployAttemptsPage(ctx, name, f)
		return out, err
	}
	f.Limit = deployAttemptPageSize
	var all []DeployAttemptResource
	for range deployAttemptMaxPages() {
		page, next, err := c.ListDeployAttemptsPage(ctx, name, f)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if next == "" {
			break
		}
		f.Cursor = next
	}
	return all, nil
}

// ListDeployAttempts calls GET /api/v1/apps/{name}/deploy-attempts: the
// real, row-per-trigger-call deploy history for name, newest first, following
// the server's pages up to the page cap.
// Additive to GetDeployStatus's reconcile conditions, not a replacement.
func (c *Client) ListDeployAttempts(ctx context.Context, name string) ([]DeployAttemptResource, error) {
	return c.ListDeployAttemptsFiltered(ctx, name, DeployAttemptFilter{All: true})
}

// GetDeploy calls GET /api/v1/apps/{name}/deploys/{deployId}: one deploy
// attempt with its structured failure. deployID may be "latest".
func (c *Client) GetDeploy(ctx context.Context, name, deployID string) (DeployAttemptResource, error) {
	var out DeployAttemptResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/deploys/"+PathEscape(deployID), nil, &out)
	return out, err
}

// DownloadDeployLog returns one deploy attempt's full log as raw text.
// It bypasses do() for the same reason as DownloadAuditLogCSVPage.
// not a JSON value to decode.
func (c *Client) DownloadDeployLog(ctx context.Context, name, deployID string) ([]byte, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/deploys/" + PathEscape(deployID) + "/logs/download"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call, not attacker-controlled input
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(http.MethodGet, c.baseURL+path, "", time.Since(start), err)
		return nil, fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodGet, c.baseURL+path, resp.Status, time.Since(start), nil)

	data, err := httpx.ReadAll(resp.Body, httpx.MaxDownload)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	return data, nil
}

// downloadRaw GETs path and returns the raw response body, shared by backup downloads.
// app-volume backups) rather than one.
func (c *Client) downloadRaw(ctx context.Context, path string) ([]byte, error) {
	data, _, err := c.downloadRawWithHeader(ctx, path)
	return data, err
}

// downloadRawWithHeader is downloadRaw for endpoints that report limits in response headers.
func (c *Client) downloadRawWithHeader(ctx context.Context, path string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call, not attacker-controlled input
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(http.MethodGet, c.baseURL+path, "", time.Since(start), err)
		return nil, nil, fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodGet, c.baseURL+path, resp.Status, time.Since(start), nil)

	data, err := httpx.ReadAll(resp.Body, httpx.MaxDownload)
	if err != nil {
		return nil, nil, fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	return data, resp.Header, nil
}

// DownloadBackupTo streams one backup object into w without holding it in
// memory, so dumps past httpx.MaxDownload still work. It returns bytes written.
func (c *Client) DownloadBackupTo(ctx context.Context, name, historyID string, w io.Writer) (int64, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/backups/" + PathEscape(historyID) + "/download"
	return c.downloadTo(ctx, path, w)
}

// downloadTo streams a GET response body into w, mapping non-2xx to an APIError.
func (c *Client) downloadTo(ctx context.Context, path string, w io.Writer) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	start := time.Now()
	resp, err := c.transferClient().Do(req) //nolint:gosec // same target as above
	if err != nil {
		TraceRequest(http.MethodGet, c.baseURL+path, "", time.Since(start), err)
		return 0, fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodGet, c.baseURL+path, resp.Status, time.Since(start), nil)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := httpx.ReadAll(resp.Body, httpx.MaxDownload)
		return 0, &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	n, err := io.Copy(w, resp.Body)
	if err != nil {
		return n, fmt.Errorf("stream response body: %w", err)
	}
	return n, nil
}

// DownloadBackup calls GET /api/v1/databases/{name}/backups/{historyId}/download:
// one succeeded database backup's own object, streamed straight through
// as raw bytes so a caller can write it to a local file.
func (c *Client) DownloadBackup(ctx context.Context, name, historyID string) ([]byte, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/backups/" + PathEscape(historyID) + "/download"
	return c.downloadRaw(ctx, path)
}

// DownloadVolumeBackup calls
// GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/download:
// the app service volume counterpart of DownloadBackup above.
func (c *Client) DownloadVolumeBackup(ctx context.Context, name, volume, historyID string) ([]byte, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/volumes/" + PathEscape(volume) + "/backups/" + PathEscape(historyID) + "/download"
	return c.downloadRaw(ctx, path)
}

// ListControlPlaneBackups calls GET /api/v1/system/backups, newest first.
func (c *Client) ListControlPlaneBackups(ctx context.Context) ([]ControlPlaneBackup, error) {
	var out []ControlPlaneBackup
	err := c.do(ctx, http.MethodGet, "/api/v1/system/backups", nil, &out)
	return out, err
}

// CreateControlPlaneBackup calls POST /api/v1/system/backups.
func (c *Client) CreateControlPlaneBackup(ctx context.Context) (ControlPlaneBackup, error) {
	var out ControlPlaneBackup
	err := c.do(ctx, http.MethodPost, "/api/v1/system/backups", nil, &out)
	return out, err
}

// DownloadControlPlaneBackup calls GET /api/v1/system/backups/{name}/download
// and returns the raw SQLite file.
func (c *Client) DownloadControlPlaneBackup(ctx context.Context, name string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/system/backups/"+PathEscape(name)+"/download")
}

// VerifyControlPlaneBackup calls POST /api/v1/system/backups/{name}/verify.
// A failed check is a normal response with ok false, not an error.
func (c *Client) VerifyControlPlaneBackup(ctx context.Context, name string) (ControlPlaneBackupVerification, error) {
	var out ControlPlaneBackupVerification
	err := c.do(ctx, http.MethodPost, "/api/v1/system/backups/"+PathEscape(name)+"/verify", nil, &out)
	return out, err
}

// DeleteControlPlaneBackup calls DELETE /api/v1/system/backups/{name}.
func (c *Client) DeleteControlPlaneBackup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/system/backups/"+PathEscape(name), nil, nil)
}

// ListCertificates calls GET /api/v1/certificates: every certificate
// currently in this control plane's certmagic storage, healthy or not.
// An empty slice means no certificate has ever been issued, not an
// error.
func (c *Client) ListCertificates(ctx context.Context) ([]CertificateResource, error) {
	var out []CertificateResource
	err := c.do(ctx, http.MethodGet, "/api/v1/certificates", nil, &out)
	return out, err
}

// GetOAuthSettings calls GET /api/v1/settings/oauth: every OAuth sign-in
// provider's current configuration.
func (c *Client) GetOAuthSettings(ctx context.Context) ([]OAuthProviderSettingsResource, error) {
	var out []OAuthProviderSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/oauth", nil, &out)
	return out, err
}

// GetIngressSettings calls GET /api/v1/settings/ingress.
func (c *Client) GetIngressSettings(ctx context.Context) (IngressSettingsResource, error) {
	var out IngressSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ingress", nil, &out)
	return out, err
}

// UpdateIngressSettings calls PUT /api/v1/settings/ingress.
func (c *Client) UpdateIngressSettings(ctx context.Context, req IngressSettingsResource) (IngressSettingsResource, error) {
	var out IngressSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/ingress", req, &out)
	return out, err
}

// GetHTTPSStatus calls GET /api/v1/settings/ingress/https.
func (c *Client) GetHTTPSStatus(ctx context.Context) (HTTPSStatusResource, error) {
	var out HTTPSStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ingress/https", nil, &out)
	return out, err
}

// EnableHTTPS calls POST /api/v1/settings/ingress/https.
func (c *Client) EnableHTTPS(ctx context.Context, req EnableHTTPSRequest) (HTTPSStatusResource, error) {
	var out HTTPSStatusResource
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/ingress/https", req, &out)
	return out, err
}

// GetDeployURLCopies calls GET /api/v1/settings/deploy-url-copies.
func (c *Client) GetDeployURLCopies(ctx context.Context) (DeployURLCopiesResource, error) {
	var out DeployURLCopiesResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/deploy-url-copies", nil, &out)
	return out, err
}

// SetDeployURLCopies calls PUT /api/v1/settings/deploy-url-copies; an empty mode clears the stored value.
func (c *Client) SetDeployURLCopies(ctx context.Context, mode string) (DeployURLCopiesResource, error) {
	var out DeployURLCopiesResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/deploy-url-copies", map[string]string{"mode": mode}, &out)
	return out, err
}

// ListSSHKeys calls GET /api/v1/settings/ssh-keys.
func (c *Client) ListSSHKeys(ctx context.Context) ([]AccountSSHKey, error) {
	var out []AccountSSHKey
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ssh-keys", nil, &out)
	return out, err
}

// AddSSHKey calls POST /api/v1/settings/ssh-keys.
func (c *Client) AddSSHKey(ctx context.Context, name, publicKey string) (AccountSSHKey, error) {
	var out AccountSSHKey
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/ssh-keys", map[string]string{"name": name, "public_key": publicKey}, &out)
	return out, err
}

// DeleteSSHKey calls DELETE /api/v1/settings/ssh-keys/{id}.
func (c *Client) DeleteSSHKey(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/settings/ssh-keys/"+PathEscape(id))
}

// GetBrandSettings calls GET /api/v1/settings/brand.
func (c *Client) GetBrandSettings(ctx context.Context) (BrandSettingsResource, error) {
	var out BrandSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/brand", nil, &out)
	return out, err
}

// SetBrandSettings calls PUT /api/v1/settings/brand; an empty field clears that edit.
func (c *Client) SetBrandSettings(ctx context.Context, o BrandOverrides) (BrandSettingsResource, error) {
	var out BrandSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/brand", o, &out)
	return out, err
}

// GetUpdateSettings calls GET /api/v1/updates/settings.
func (c *Client) GetUpdateSettings(ctx context.Context) (UpdateSettingsResource, error) {
	var out UpdateSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/updates/settings", nil, &out)
	return out, err
}

// SetUpdateSettings calls PUT /api/v1/updates/settings.
func (c *Client) SetUpdateSettings(ctx context.Context, req UpdateSettingsResource) (UpdateSettingsResource, error) {
	var out UpdateSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/updates/settings", req, &out)
	return out, err
}

// GetDashboardURL calls GET /api/v1/settings/dashboard-url.
func (c *Client) GetDashboardURL(ctx context.Context) (DashboardURLResource, error) {
	var out DashboardURLResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/dashboard-url", nil, &out)
	return out, err
}

// UpdateDashboardURL calls PUT /api/v1/settings/dashboard-url.
func (c *Client) UpdateDashboardURL(ctx context.Context, req DashboardURLResource) (DashboardURLResource, error) {
	var out DashboardURLResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/dashboard-url", req, &out)
	return out, err
}

// RuntimeSettingResource mirrors one entry of /api/v1/settings/runtime. Value and
// Default are typed by the setting's kind (bool, string, []string or number).
type RuntimeSettingResource struct {
	Key            string `json:"key"`
	Category       string `json:"category"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Default        any    `json:"default"`
	Value          any    `json:"value"`
	Source         string `json:"source"`
	Env            string `json:"env"`
	Apply          string `json:"apply"`
	Risk           string `json:"risk"`
	Onboarding     bool   `json:"onboarding"`
	PendingRestart bool   `json:"pending_restart"`
	UpdatedAt      string `json:"updated_at"`
	UpdatedBy      string `json:"updated_by"`
	// AllowedStrings lists the values a string setting accepts.
	AllowedStrings []string `json:"allowed_strings,omitempty"`
}

// RuntimeSettingsRestart reports whether the control plane can restart itself and has a restart pending.
type RuntimeSettingsRestart struct {
	Supported      bool `json:"supported"`
	PendingRestart bool `json:"pending_restart"`
}

// RuntimeSettingsListResource mirrors the body of GET /api/v1/settings/runtime.
type RuntimeSettingsListResource struct {
	Settings []RuntimeSettingResource `json:"settings"`
	Restart  RuntimeSettingsRestart   `json:"restart"`
}

// RuntimeSettingWrite is the PUT body. ConfirmWeakening is only set for settings whose risk is weakens_security.
type RuntimeSettingWrite struct {
	Value            any  `json:"value"`
	ConfirmWeakening bool `json:"confirm_weakening,omitempty"`
	// ExpectUpdatedAt and ExpectValue make the write compare-and-set; a mismatch is a 409.
	ExpectUpdatedAt string `json:"expect_updated_at,omitempty"`
	ExpectValue     any    `json:"expect_value,omitempty"`
}

// GetRuntimeSettings calls GET /api/v1/settings/runtime.
func (c *Client) GetRuntimeSettings(ctx context.Context) (RuntimeSettingsListResource, error) {
	var out RuntimeSettingsListResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/runtime", nil, &out)
	return out, err
}

// GetRuntimeSetting calls GET /api/v1/settings/runtime/{key}.
func (c *Client) GetRuntimeSetting(ctx context.Context, key string) (RuntimeSettingResource, error) {
	var out RuntimeSettingResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/runtime/"+url.PathEscape(key), nil, &out)
	return out, err
}

// PutRuntimeSetting calls PUT /api/v1/settings/runtime/{key}.
func (c *Client) PutRuntimeSetting(ctx context.Context, key string, req RuntimeSettingWrite) (RuntimeSettingResource, error) {
	var out RuntimeSettingResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/runtime/"+url.PathEscape(key), req, &out)
	return out, err
}

// DeleteRuntimeSetting calls DELETE /api/v1/settings/runtime/{key}, dropping the saved value.
// confirmWeakening acknowledges a reset that restores a weaker env or default value.
func (c *Client) DeleteRuntimeSetting(ctx context.Context, key string, confirmWeakening bool) (RuntimeSettingResource, error) {
	var out RuntimeSettingResource
	path := "/api/v1/settings/runtime/" + url.PathEscape(key)
	if confirmWeakening {
		path += "?confirm_weakening=true"
	}
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// ApplyRuntimeSettings calls POST /api/v1/settings/runtime/apply.
func (c *Client) ApplyRuntimeSettings(ctx context.Context) (map[string]any, error) {
	out := map[string]any{}
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/runtime/apply", nil, &out)
	return out, err
}

// GetSetupStatus calls GET /api/v1/auth/setup-status.
func (c *Client) GetSetupStatus(ctx context.Context) (SetupStatusResource, error) {
	var out SetupStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/auth/setup-status", nil, &out)
	return out, err
}

// GetAIAssistantSettings calls GET /api/v1/settings/ai-assistant.
func (c *Client) GetAIAssistantSettings(ctx context.Context) (AIAssistantSettingsResource, error) {
	var out AIAssistantSettingsResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ai-assistant", nil, &out)
	return out, err
}

// ListAIProviders calls GET /api/v1/settings/ai-assistant/providers.
func (c *Client) ListAIProviders(ctx context.Context) ([]AIProviderResource, error) {
	var out []AIProviderResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ai-assistant/providers", nil, &out)
	return out, err
}

// SetAIProvider calls PUT /api/v1/settings/ai-assistant/providers/{id}.
func (c *Client) SetAIProvider(ctx context.Context, id string, req SetAIProviderRequest) (AIProviderResource, error) {
	var out AIProviderResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/ai-assistant/providers/"+url.PathEscape(id), req, &out)
	return out, err
}

// TestAIProvider calls POST /api/v1/settings/ai-assistant/providers/{id}/test.
func (c *Client) TestAIProvider(ctx context.Context, id string) (AIProviderTestResource, error) {
	var out AIProviderTestResource
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/ai-assistant/providers/"+url.PathEscape(id)+"/test", nil, &out)
	return out, err
}

// DeleteAIProvider calls DELETE /api/v1/settings/ai-assistant/providers/{id}.
func (c *Client) DeleteAIProvider(ctx context.Context, id string) (AIProviderResource, error) {
	var out AIProviderResource
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/ai-assistant/providers/"+url.PathEscape(id), nil, &out)
	return out, err
}

// ListAIProviderModels calls GET /api/v1/settings/ai-assistant/providers/{id}/models.
func (c *Client) ListAIProviderModels(ctx context.Context, id string) ([]AIModelResource, error) {
	var out []AIModelResource
	err := c.do(ctx, http.MethodGet, "/api/v1/settings/ai-assistant/providers/"+url.PathEscape(id)+"/models", nil, &out)
	return out, err
}

// SetAIChoice calls PUT /api/v1/settings/ai-assistant.
func (c *Client) SetAIChoice(ctx context.Context, req AIChoiceRequest) (AIAssistantSettingsResource, error) {
	var out AIAssistantSettingsResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/ai-assistant", req, &out)
	return out, err
}

// GetAIUsage calls GET /api/v1/ai/usage?days=N.
func (c *Client) GetAIUsage(ctx context.Context, days int) (AIUsageResource, error) {
	var out AIUsageResource
	err := c.do(ctx, http.MethodGet, "/api/v1/ai/usage?days="+strconv.Itoa(days), nil, &out)
	return out, err
}

// CreateAIChatSession calls POST /api/v1/ai/sessions.
func (c *Client) CreateAIChatSession(ctx context.Context) (AIChatSessionCreatedResource, error) {
	var out AIChatSessionCreatedResource
	err := c.do(ctx, http.MethodPost, "/api/v1/ai/sessions", nil, &out)
	return out, err
}

// ListAIChatSessions calls GET /api/v1/ai/sessions.
func (c *Client) ListAIChatSessions(ctx context.Context) ([]AIChatSessionSummaryResource, error) {
	var out []AIChatSessionSummaryResource
	err := c.do(ctx, http.MethodGet, "/api/v1/ai/sessions", nil, &out)
	return out, err
}

// GetAIChatSession calls GET /api/v1/ai/sessions/{id}: the full transcript.
func (c *Client) GetAIChatSession(ctx context.Context, id string) (AIChatSessionResource, error) {
	var out AIChatSessionResource
	err := c.do(ctx, http.MethodGet, "/api/v1/ai/sessions/"+PathEscape(id), nil, &out)
	return out, err
}

// DeleteAIChatSession calls DELETE /api/v1/ai/sessions/{id}.
func (c *Client) DeleteAIChatSession(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/ai/sessions/"+PathEscape(id), nil, nil)
}

// SendAIChatMessage calls POST /api/v1/ai/sessions/{id}/messages: sends
// content as a new user message and streams the assistant's turn,
// calling onEvent for every SSE event in arrival order (see
// AIChatSSEEvent's own doc comment for the four shapes). Returns once
// the server sends "done" or the connection ends, matching
// streamLogEvents' own contract.
func (c *Client) SendAIChatMessage(ctx context.Context, sessionID, content string, onEvent func(AIChatSSEEvent) error) error {
	path := "/api/v1/ai/sessions/" + PathEscape(sessionID) + "/messages"
	return streamSSE(ctx, c, http.MethodPost, path, CreateAIChatMessageRequest{Content: content}, onEvent)
}

// ResolveAIChatConfirmation calls POST
// /api/v1/ai/sessions/{id}/confirmations/{confirmationID}: approves or
// rejects a pending mutating tool call, streaming the turn's
// continuation the same way SendAIChatMessage does.
func (c *Client) ResolveAIChatConfirmation(ctx context.Context, sessionID, confirmationID string, approve bool, onEvent func(AIChatSSEEvent) error) error {
	path := "/api/v1/ai/sessions/" + PathEscape(sessionID) + "/confirmations/" + PathEscape(confirmationID)
	return streamSSE(ctx, c, http.MethodPost, path, ResolveAIChatConfirmationRequest{Approve: approve}, onEvent)
}

// SetAppStorage calls PUT /api/v1/apps/{name}/storage: attaches an
// already-connected backup target to name as its object-storage
// credential source.
func (c *Client) SetAppStorage(ctx context.Context, name, storageTargetID string) (AppStorageResource, error) {
	var out AppStorageResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/storage", SetAppStorageRequest{StorageTargetID: storageTargetID}, &out)
	return out, err
}

// ClearAppStorage calls DELETE /api/v1/apps/{name}/storage: detaches
// name's object-storage credential source.
func (c *Client) ClearAppStorage(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/storage", nil, nil)
}

// ListGitProviders calls GET /api/v1/git-providers: a capability
// summary (connected, can list branches, can register a webhook, can
// auth-clone) for every git provider this control plane knows about, in
// one call rather than three separate per-provider status checks.
func (c *Client) ListGitProviders(ctx context.Context) ([]GitProviderResource, error) {
	var out []GitProviderResource
	err := c.do(ctx, http.MethodGet, "/api/v1/git-providers", nil, &out)
	return out, err
}

// GetGitHubAppStatus calls GET /api/v1/github-app: the connection
// status (not connected / connected / connected but not yet installed).
func (c *Client) GetGitHubAppStatus(ctx context.Context) (GitHubAppStatusResource, error) {
	var out GitHubAppStatusResource
	err := c.do(ctx, http.MethodGet, "/api/v1/github-app", nil, &out)
	return out, err
}

// DisconnectGitHubApp calls DELETE /api/v1/github-app: forgets the
// stored connection locally. Does not uninstall or delete the App on
// GitHub's own side.
func (c *Client) DisconnectGitHubApp(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/github-app", nil, nil)
}

// ListGitHubAppRepos calls GET /api/v1/github-app/repos: every
// repository every connected installation can access, plus one error
// per installation that failed to list (migrations/0282 made
// installations one-to-many).
func (c *Client) ListGitHubAppRepos(ctx context.Context) (GitHubAppRepoListResource, error) {
	var out GitHubAppRepoListResource
	err := c.do(ctx, http.MethodGet, "/api/v1/github-app/repos", nil, &out)
	return out, err
}

// ListGitHubAppInstallations calls GET
// /api/v1/github-app/installations: every connected GitHub account/org,
// plus the URL to connect another one.
func (c *Client) ListGitHubAppInstallations(ctx context.Context) (GitHubAppInstallationListResource, error) {
	var out GitHubAppInstallationListResource
	err := c.do(ctx, http.MethodGet, "/api/v1/github-app/installations", nil, &out)
	return out, err
}

// ConnectGitHubAppInstallation calls POST
// /api/v1/github-app/installations: records an installation an operator confirmed.
func (c *Client) ConnectGitHubAppInstallation(ctx context.Context, installationID int64) (GitHubAppPendingInstallationResource, error) {
	var out GitHubAppPendingInstallationResource
	req := map[string]int64{"installation_id": installationID}
	err := c.do(ctx, http.MethodPost, "/api/v1/github-app/installations", req, &out)
	return out, err
}

// PreviewGitHubAppInstallation calls GET
// /api/v1/github-app/installations/{id}/preview: names the account before it is connected.
func (c *Client) PreviewGitHubAppInstallation(ctx context.Context, installationID int64) (GitHubAppPendingInstallationResource, error) {
	var out GitHubAppPendingInstallationResource
	err := c.do(ctx, http.MethodGet, "/api/v1/github-app/installations/"+strconv.FormatInt(installationID, 10)+"/preview", nil, &out)
	return out, err
}

// DeleteGitHubAppInstallation calls DELETE
// /api/v1/github-app/installations/{id}: disconnects one account/org.
// Refused with a 409 (surfaced as *APIError) while a git source still
// points at a repo under that account.
func (c *Client) DeleteGitHubAppInstallation(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/github-app/installations/"+strconv.FormatInt(id, 10), nil, nil)
}

// ListGitHubAppBranches calls GET
// /api/v1/github-app/repos/{owner}/{repo}/branches.
func (c *Client) ListGitHubAppBranches(ctx context.Context, owner, repo string) ([]GitAppBranchResource, error) {
	var out []GitAppBranchResource
	err := c.do(ctx, http.MethodGet, "/api/v1/github-app/repos/"+PathEscape(owner)+"/"+PathEscape(repo)+"/branches", nil, &out)
	return out, err
}

// UseGitHubRepoAsSource calls POST
// /api/v1/github-app/repos/{owner}/{repo}/use-as-source: connects the
// repo as req.AppName's git source and registers a push webhook.
func (c *Client) UseGitHubRepoAsSource(ctx context.Context, owner, repo string, req UseRepoAsSourceRequest) (UseGitHubRepoAsSourceResponse, error) {
	var out UseGitHubRepoAsSourceResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/github-app/repos/"+PathEscape(owner)+"/"+PathEscape(repo)+"/use-as-source", req, &out)
	return out, err
}

// ListStaticSites calls GET /api/v1/static-sites: every build.type:
// static site currently served directly through embedded Caddy.
func (c *Client) ListStaticSites(ctx context.Context) ([]StaticSiteResource, error) {
	var out []StaticSiteResource
	err := c.do(ctx, http.MethodGet, "/api/v1/static-sites", nil, &out)
	return out, err
}

// DeleteStaticSite calls DELETE /api/v1/static-sites/{name}.
func (c *Client) DeleteStaticSite(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/static-sites/"+PathEscape(name), nil, nil)
}

// PathEscape guards against a name containing characters that would
// otherwise change the request's URL shape (a "/" turning one path
// segment into two, for instance). Server-side validation is the real
// authority on what a valid app name is; this only protects request
// construction from building a request to the wrong path. Exported for
// the same reuse reason as ExtractErrorMessage.
func PathEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), "/", "%2F")
}

// ListOrphans calls GET /api/v1/system/orphans: every leftover container and
// volume across nodes with its grace period status. Removes nothing.
func (c *Client) ListOrphans(ctx context.Context) (OrphanReport, error) {
	var out OrphanReport
	err := c.do(ctx, http.MethodGet, "/api/v1/system/orphans", nil, &out)
	return out, err
}

// ReapOrphans calls POST /api/v1/system/orphans/reap: one reaper pass now.
// dryRun reports what would go without removing it.
func (c *Client) ReapOrphans(ctx context.Context, dryRun bool) (OrphanReport, error) {
	var out OrphanReport
	path := "/api/v1/system/orphans/reap"
	if dryRun {
		path += "?dry_run=true"
	}
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// StartMajorUpgrade calls POST /api/v1/databases/{name}/major-upgrade.
func (c *Client) StartMajorUpgrade(ctx context.Context, name, version string) (MajorUpgradeResource, error) {
	var out MajorUpgradeResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/major-upgrade", map[string]string{"version": version, "confirm": name}, &out)
	return out, err
}

// MajorUpgradeCheck is the go/no-go answer of GET .../major-upgrade/check.
type MajorUpgradeCheck struct {
	Go            bool     `json:"go"`
	Reasons       []string `json:"reasons"`
	MaxAgeSeconds int64    `json:"max_age_seconds"`
	FromVersion   string   `json:"from_version"`
	ToVersion     string   `json:"to_version"`
	RestorePoint  *struct {
		BackupID   string `json:"backup_id"`
		FinishedAt string `json:"finished_at"`
		AgeSeconds int64  `json:"age_seconds"`
	} `json:"restore_point,omitempty"`
}

// CheckMajorUpgrade calls GET /api/v1/databases/{name}/major-upgrade/check without changing anything.
func (c *Client) CheckMajorUpgrade(ctx context.Context, name, version string) (MajorUpgradeCheck, error) {
	var out MajorUpgradeCheck
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/major-upgrade/check?version="+url.QueryEscape(version), nil, &out)
	return out, err
}

// ListMajorUpgrades calls GET /api/v1/databases/{name}/major-upgrades.
func (c *Client) ListMajorUpgrades(ctx context.Context, name string) ([]MajorUpgradeResource, error) {
	var out []MajorUpgradeResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/major-upgrades", nil, &out)
	return out, err
}

// RollbackMajorUpgrade calls POST .../major-upgrades/{id}/rollback.
func (c *Client) RollbackMajorUpgrade(ctx context.Context, name, id string) (MajorUpgradeResource, error) {
	var out MajorUpgradeResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/major-upgrades/"+PathEscape(id)+"/rollback", map[string]string{"confirm": name}, &out)
	return out, err
}

// DiscardMajorUpgradeSnapshot calls DELETE .../major-upgrades/{id}/snapshot.
func (c *Client) DiscardMajorUpgradeSnapshot(ctx context.Context, name, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/databases/"+PathEscape(name)+"/major-upgrades/"+PathEscape(id)+"/snapshot", nil, nil)
}

// BaseURL returns the control plane origin this client talks to.
func (c *Client) BaseURL() string { return c.baseURL }

// CleanupUsage is the measured reclaimable data for one cleanup target.
type CleanupUsage struct {
	Rows   int64  `json:"rows"`
	Bytes  int64  `json:"bytes"`
	Oldest string `json:"oldest,omitempty"`
}

// CleanupRunResource is one entry in the cleanup run history.
type CleanupRunResource struct {
	ID         int64  `json:"id"`
	Target     string `json:"target"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	Days       int    `json:"days"`
	DryRun     bool   `json:"dry_run"`
	Rows       int64  `json:"rows"`
	Bytes      int64  `json:"bytes"`
	Trigger    string `json:"trigger"`
	Actor      string `json:"actor,omitempty"`
	Error      string `json:"error,omitempty"`
}

// CleanupTargetResource is one cleanup target as listed by GET /api/v1/cleanup.
type CleanupTargetResource struct {
	ID          string              `json:"id"`
	Category    string              `json:"category"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	PolicyKey   string              `json:"policy_key"`
	Days        int                 `json:"days"`
	Source      string              `json:"source,omitempty"`
	Mode        string              `json:"mode"`
	Origin      string              `json:"origin"`
	Destructive bool                `json:"destructive"`
	Floor       int                 `json:"floor"`
	Usage       CleanupUsage        `json:"usage"`
	LastRun     *CleanupRunResource `json:"last_run,omitempty"`
	NextRun     string              `json:"next_run,omitempty"`
}

// CleanupScheduler reports whether the cleanup scheduler runs and how often.
type CleanupScheduler struct {
	Enabled  bool   `json:"enabled"`
	Interval string `json:"interval"`
}

// CleanupListResource is the body of GET /api/v1/cleanup.
type CleanupListResource struct {
	Targets   []CleanupTargetResource `json:"targets"`
	Scheduler CleanupScheduler        `json:"scheduler"`
}

// CleanupImpact is the body of POST /api/v1/cleanup/{id}/preview.
type CleanupImpact struct {
	Rows  int64 `json:"rows"`
	Bytes int64 `json:"bytes"`
}

// CleanupRunResult is the body of POST /api/v1/cleanup/{id}/run.
type CleanupRunResult struct {
	Target        string `json:"target"`
	Days          int    `json:"days"`
	DryRun        bool   `json:"dry_run"`
	Rows          int64  `json:"rows"`
	Bytes         int64  `json:"bytes"`
	MoreRemaining bool   `json:"more_remaining,omitempty"`
	Error         string `json:"error,omitempty"`
}

// CleanupRunsPage is the body of GET /api/v1/cleanup/runs.
type CleanupRunsPage struct {
	Runs       []CleanupRunResource `json:"runs"`
	NextCursor string               `json:"next_cursor,omitempty"`
}

// CleanupRunsQuery filters ListCleanupRuns. Empty fields are not sent.
type CleanupRunsQuery struct {
	Target string
	Since  string
}

type cleanupDaysRequest struct {
	Days *int `json:"days,omitempty"`
}

type cleanupRunRequest struct {
	Days   *int `json:"days,omitempty"`
	DryRun bool `json:"dry_run,omitempty"`
}

type cleanupModeRequest struct {
	Mode string `json:"mode"`
}

// GetCleanup calls GET /api/v1/cleanup.
func (c *Client) GetCleanup(ctx context.Context) (CleanupListResource, error) {
	var out CleanupListResource
	err := c.do(ctx, http.MethodGet, "/api/v1/cleanup", nil, &out)
	return out, err
}

// PreviewCleanup calls POST /api/v1/cleanup/{id}/preview. A nil days uses the target's policy.
func (c *Client) PreviewCleanup(ctx context.Context, id string, days *int) (CleanupImpact, error) {
	var out CleanupImpact
	err := c.do(ctx, http.MethodPost, "/api/v1/cleanup/"+url.PathEscape(id)+"/preview", cleanupDaysRequest{Days: days}, &out)
	return out, err
}

// RunCleanup calls POST /api/v1/cleanup/{id}/run. A dry run records what would be deleted and writes nothing.
func (c *Client) RunCleanup(ctx context.Context, id string, days *int, dryRun bool) (CleanupRunResult, error) {
	var out CleanupRunResult
	err := c.do(ctx, http.MethodPost, "/api/v1/cleanup/"+url.PathEscape(id)+"/run", cleanupRunRequest{Days: days, DryRun: dryRun}, &out)
	return out, err
}

// SetCleanupMode calls PUT /api/v1/cleanup/{id}/mode with off, preview or on.
func (c *Client) SetCleanupMode(ctx context.Context, id, mode string) (CleanupTargetResource, error) {
	var out CleanupTargetResource
	err := c.do(ctx, http.MethodPut, "/api/v1/cleanup/"+url.PathEscape(id)+"/mode", cleanupModeRequest{Mode: mode}, &out)
	return out, err
}

// ListCleanupRuns calls GET /api/v1/cleanup/runs with the filters that are set.
func (c *Client) ListCleanupRuns(ctx context.Context, q CleanupRunsQuery) (CleanupRunsPage, error) {
	v := url.Values{}
	if q.Target != "" {
		v.Set("target", q.Target)
	}
	if q.Since != "" {
		v.Set("since", q.Since)
	}
	path := "/api/v1/cleanup/runs"
	if enc := v.Encode(); enc != "" {
		path += "?" + enc
	}
	var out CleanupRunsPage
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ListTemplateCompat calls GET /api/v1/templates/compat: the templates that
// could not install on this host and what unlocks each.
func (c *Client) ListTemplateCompat(ctx context.Context) ([]TemplateCompatItem, error) {
	var out []TemplateCompatItem
	err := c.do(ctx, http.MethodGet, "/api/v1/templates/compat", nil, &out)
	return out, err
}

// CommitSigningResource is an app's signed-commit policy.
type CommitSigningResource struct {
	Required    bool     `json:"required"`
	AllowedKeys []string `json:"allowed_keys"`
}

// GetCommitSigning calls GET /api/v1/apps/{name}/commit-signing.
func (c *Client) GetCommitSigning(ctx context.Context, name string) (CommitSigningResource, error) {
	var out CommitSigningResource
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/commit-signing", nil, &out)
	return out, err
}

// PutCommitSigning calls PUT /api/v1/apps/{name}/commit-signing.
func (c *Client) PutCommitSigning(ctx context.Context, name string, in CommitSigningResource) (CommitSigningResource, error) {
	var out CommitSigningResource
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/commit-signing", in, &out)
	return out, err
}

// GitHubAppPendingInstallationResource is an installation of the App, by GitHub's own id.
type GitHubAppPendingInstallationResource struct {
	InstallationID int64  `json:"installation_id"`
	AccountLogin   string `json:"account_login"`
	AccountType    string `json:"account_type"`
}

// NodeWakeResource is GET /api/v1/nodes/{id}/wake.
type NodeWakeResource struct {
	NodeID     string `json:"node_id"`
	MAC        string `json:"mac"`
	Broadcast  string `json:"broadcast,omitempty"`
	LastWakeAt string `json:"last_wake_at,omitempty"`
	CameUpAt   string `json:"came_up_at,omitempty"`
	Configured bool   `json:"configured"`
	Online     bool   `json:"online"`
}

// GetNodeWake calls GET /api/v1/nodes/{id}/wake.
func (c *Client) GetNodeWake(ctx context.Context, id string) (NodeWakeResource, error) {
	var out NodeWakeResource
	err := c.do(ctx, http.MethodGet, nodePath(id)+"/wake", nil, &out)
	return out, err
}

// SetNodeWake calls PUT /api/v1/nodes/{id}/wake; an empty mac removes the settings.
func (c *Client) SetNodeWake(ctx context.Context, id, mac, broadcast string) (NodeWakeResource, error) {
	var out NodeWakeResource
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/wake", map[string]string{"mac": mac, "broadcast": broadcast}, &out)
	return out, err
}

// WakeNode calls POST /api/v1/nodes/{id}/wake.
func (c *Client) WakeNode(ctx context.Context, id string) (NodeWakeResource, error) {
	var out NodeWakeResource
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/wake", nil, &out)
	return out, err
}

// SetSecretExpiry calls PUT /api/v1/apps/{name}/secrets/{key}/expiry; an empty value clears it.
func (c *Client) SetSecretExpiry(ctx context.Context, name, key, expiresAt string) error {
	body := struct {
		ExpiresAt string `json:"expires_at"`
	}{expiresAt}
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key)+"/expiry", body, nil)
}

// ExpiringSecretResource is one secret near its expiry date: names and dates only.
type ExpiringSecretResource struct {
	App       string `json:"app"`
	Key       string `json:"key"`
	ExpiresAt string `json:"expires_at"`
	DaysLeft  int    `json:"days_left"`
	Expired   bool   `json:"expired"`
}

// ExpiringSecretsResponse is the response of GET /api/v1/secrets/expiring.
type ExpiringSecretsResponse struct {
	WarnDays int                      `json:"warn_days"`
	Items    []ExpiringSecretResource `json:"items"`
}

// ExpiringSecrets calls GET /api/v1/secrets/expiring; days 0 uses the server setting.
func (c *Client) ExpiringSecrets(ctx context.Context, days int) (ExpiringSecretsResponse, error) {
	path := "/api/v1/secrets/expiring"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	var out ExpiringSecretsResponse
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetProxyConfig calls GET /api/v1/network/proxy/config, optionally narrowed to one app or node.
func (c *Client) GetProxyConfig(ctx context.Context, app, node string) (ProxyConfigResource, error) {
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if node != "" {
		q.Set("node", node)
	}
	path := "/api/v1/network/proxy/config"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out ProxyConfigResource
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// EvaluateFlag calls POST /ofrep/v1/evaluate/flags/{key}, the OpenFeature evaluation of one flag.
func (c *Client) EvaluateFlag(ctx context.Context, key string, evalContext map[string]string) (ofrep.Success, error) {
	var out ofrep.Success
	err := c.do(ctx, http.MethodPost, "/ofrep/v1/evaluate/flags/"+PathEscape(key), map[string]any{"context": evalContext}, &out)
	return out, err
}

// EvaluateFlags calls POST /ofrep/v1/evaluate/flags for every flag the token can read.
func (c *Client) EvaluateFlags(ctx context.Context, evalContext map[string]string) (ofrep.Bulk, error) {
	var out ofrep.Bulk
	err := c.do(ctx, http.MethodPost, "/ofrep/v1/evaluate/flags", map[string]any{"context": evalContext}, &out)
	return out, err
}
