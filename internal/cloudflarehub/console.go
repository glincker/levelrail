package cloudflarehub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrRateLimited means Cloudflare still answered 429 after the one Retry-After retry.
	ErrRateLimited = errors.New("cloudflare rate limit reached, try again later")
	// ErrNotFound means Cloudflare answered 404 for the resource.
	ErrNotFound = errors.New("cloudflare resource not found")
)

// ForbiddenError is a 403 from Cloudflare. Permission names the missing permission group
// when the response or the request path says so.
type ForbiddenError struct {
	Permission string
	Message    string
}

func (e *ForbiddenError) Error() string {
	// ref: 2dd681c322ba
	if e.Permission != "" {
		return "cloudflare token lacks the permission: " + e.Permission
	}
	return "cloudflare token is not allowed to do this"
}

// APIError is any other failed Cloudflare answer, with its messages and no token.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("cloudflare returned %d: %s", e.Status, e.Message)
}

const (
	consoleMaxBody    = 4 << 20
	consoleMaxPages   = 50
	consolePerPage    = 50
	retryAfterFloor   = time.Second
	retryAfterCeiling = 30 * time.Second
)

// Console is a small typed client on the stored hub token. Later console slices reuse it.
type Console struct {
	token string
	base  string
	http  *http.Client
	sleep func(time.Duration)
}

// NewConsole returns a client for the live API. An empty token is ErrNotConnected on first use.
func NewConsole(token string) *Console {
	return &Console{token: token, base: BaseURL, http: &http.Client{Timeout: 30 * time.Second}}
}

// WithBase points the client at another API root, for tests.
func (c *Console) WithBase(base string) *Console { c.base = strings.TrimRight(base, "/"); return c }

// WithSleep replaces the 429 wait, for tests.
func (c *Console) WithSleep(f func(time.Duration)) *Console { c.sleep = f; return c }

type resultInfo struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalPages int `json:"total_pages"`
}

type apiEnvelope struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo *resultInfo     `json:"result_info"`
}

// Do sends one request and decodes the result into out (nil to ignore it).
func (c *Console) Do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	_, err := c.do(ctx, method, path, query, body, out)
	return err
}

// do spends the shared budget, retries a 429 with backoff and jitter, and feeds the breaker.
func (c *Console) do(ctx context.Context, method, path string, query url.Values, body, out any) (*resultInfo, error) {
	if c == nil || c.token == "" {
		return nil, ErrNotConnected
	}
	g, cfg, sleep := guardFor(c.token), currentGuardConfig(), c.sleeper(ctx)
	var info *resultInfo
	var err error
	for attempt := 0; ; attempt++ {
		if err = g.admit(ctx, cfg, sleep); err != nil {
			break
		}
		var wait time.Duration
		info, wait, err = c.once(ctx, method, path, query, body, out)
		if wait < 0 {
			break
		}
		if attempt >= guardMaxRetries {
			info, err = nil, ErrRateLimited
			break
		}
		w := backoff(wait, attempt)
		until := g.pause(w)
		sleep(w)
		g.resume(until)
	}
	g.record(ctx, cfg, err)
	return info, err
}

// once returns a wait of -1 unless the API answered 429.
func (c *Console) once(ctx context.Context, method, path string, query url.Values, body, out any) (*resultInfo, time.Duration, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, -1, fmt.Errorf("cloudflarehub: encode request: %w", err)
		}
		rdr = bytes.NewReader(b)
	}
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return nil, -1, fmt.Errorf("cloudflarehub: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, -1, ErrUnreachable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := retryAfterFloor
		if n, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && n > 0 {
			wait = min(time.Duration(n)*time.Second, retryAfterCeiling)
		}
		return nil, wait, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, consoleMaxBody))
	if err != nil {
		return nil, -1, ErrUnreachable
	}
	var env apiEnvelope
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode >= 300 || !env.Success {
		return nil, -1, classify(resp.StatusCode, path, env)
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return nil, -1, fmt.Errorf("cloudflarehub: decode result: %w", err)
		}
	}
	return env.ResultInfo, -1, nil
}

func classify(status int, path string, env apiEnvelope) error {
	msgs := make([]string, 0, len(env.Errors))
	for _, e := range env.Errors {
		msgs = append(msgs, e.Message)
	}
	msg := strings.Join(msgs, "; ")
	switch status {
	case http.StatusUnauthorized:
		return ErrInvalidToken
	case http.StatusForbidden:
		return &ForbiddenError{Permission: missingPermission(msg, path), Message: msg}
	case http.StatusNotFound:
		return ErrNotFound
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{Status: status, Message: msg}
}

// missingPermission prefers a group the response names, then a known group for the path.
func missingPermission(msg, path string) string {
	if i := strings.Index(strings.ToLower(msg), "permission"); i >= 0 {
		if j := strings.Index(msg[i:], ":"); j >= 0 {
			if g := strings.Trim(strings.TrimSpace(msg[i+j+1:]), `"'.`); g != "" && len(g) < 80 {
				return g
			}
		}
	}
	switch {
	case strings.Contains(path, "/settings"):
		return "Zone: Zone Settings"
	case strings.Contains(path, "/dns_records"):
		return "Zone: DNS"
	case strings.HasPrefix(path, "/zones"):
		return "Zone: Zone"
	}
	return ""
}

// ListAll follows result_info across pages and returns every item of a list endpoint.
func ListAll[T any](ctx context.Context, c *Console, path string, query url.Values) ([]T, error) {
	var all []T
	for page := 1; page <= consoleMaxPages; page++ {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("page", strconv.Itoa(page))
		if q.Get("per_page") == "" {
			q.Set("per_page", strconv.Itoa(consolePerPage))
		}
		var items []T
		info, err := c.do(ctx, http.MethodGet, path, q, nil, &items)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if info == nil || page >= info.TotalPages || len(items) == 0 {
			break
		}
	}
	return all, nil
}
