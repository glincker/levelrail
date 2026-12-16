// Package dohub is the DigitalOcean hub: connect with one API token and read the account inventory.
package dohub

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

// BaseURL is the public DigitalOcean API host; every path starts with /v2.
const BaseURL = "https://api.digitalocean.com"

const (
	userAgent         = "levelrail-digitalocean-hub"
	maxBody           = 8 << 20
	perPage           = 200 // the API maximum
	maxPages          = 200
	maxRetries        = 2
	retryAfterFloor   = time.Second
	retryAfterCeiling = 30 * time.Second
	requestTimeout    = 30 * time.Second
)

var (
	// ErrInvalidToken means DigitalOcean answered 401 for the token.
	ErrInvalidToken = errors.New("digitalocean rejected the token or it is not active")
	// ErrForbidden means the token lacks the scope for the read.
	ErrForbidden = errors.New("digitalocean token is not allowed to read this")
	// ErrRateLimited means DigitalOcean still answered 429 after the retries.
	ErrRateLimited = errors.New("digitalocean rate limit reached, try again later")
	// ErrUnreachable means the API could not be reached.
	ErrUnreachable = errors.New("digitalocean could not be reached")
	// ErrNotConnected means no token is stored.
	ErrNotConnected = errors.New("digitalocean is not connected")
)

// APIError is any other failed answer; the message comes from DigitalOcean and never holds the token.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	// ref: c62d0797846a
	return fmt.Sprintf("digitalocean returned %d: %s", e.Status, e.Message)
}

// Client is a client on one token; reads and the hub writes share one request path.
type Client struct {
	token string
	base  string
	http  *http.Client
	sleep func(context.Context, time.Duration)
	now   func() time.Time
}

// NewClient returns a client for the live API.
func NewClient(token string) *Client {
	return &Client{token: token, base: BaseURL, http: &http.Client{Timeout: requestTimeout}, sleep: sleepCtx, now: time.Now}
}

// WithBase points the client at another API host, for tests.
func (c *Client) WithBase(base string) *Client { c.base = strings.TrimRight(base, "/"); return c }

// WithSleep replaces the 429 wait, for tests.
func (c *Client) WithSleep(f func(context.Context, time.Duration)) *Client { c.sleep = f; return c }

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (c *Client) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	return c.send(ctx, http.MethodGet, path, q, nil)
}

// send retries a 429 after the wait DigitalOcean names; a 429 means nothing was done, so a write may retry.
func (c *Client) send(ctx context.Context, method, path string, q url.Values, payload []byte) ([]byte, error) {
	if c == nil || c.token == "" {
		return nil, ErrNotConnected
	}
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	for attempt := 0; ; attempt++ {
		body, wait, err := c.once(ctx, method, u, payload)
		if wait < 0 {
			return body, err
		}
		if attempt >= maxRetries {
			return nil, ErrRateLimited
		}
		c.sleep(ctx, wait)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
}

// once returns a negative wait unless the API answered 429.
func (c *Client) once(ctx context.Context, method, u string, payload []byte) ([]byte, time.Duration, error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, -1, ErrUnreachable
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, -1, ErrUnreachable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.rateWait(resp.Header), nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, -1, ErrUnreachable
	}
	if resp.StatusCode >= http.StatusMultipleChoices {
		return nil, -1, c.classify(resp.StatusCode, raw)
	}
	return raw, -1, nil
}

// rateWait reads Retry-After seconds, else RateLimit-Reset (a unix time), clamped.
func (c *Client) rateWait(h http.Header) time.Duration {
	wait := retryAfterFloor
	if n, err := strconv.Atoi(h.Get("Retry-After")); err == nil && n > 0 {
		wait = time.Duration(n) * time.Second
	} else if reset, err := strconv.ParseInt(h.Get("RateLimit-Reset"), 10, 64); err == nil && reset > 0 {
		wait = time.Unix(reset, 0).Sub(c.now())
	}
	return max(retryAfterFloor, min(wait, retryAfterCeiling))
}

func (c *Client) classify(status int, raw []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrInvalidToken
	case http.StatusForbidden:
		return ErrForbidden
	}
	var env struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &env)
	msg := strings.ReplaceAll(env.Message, c.token, "[redacted]")
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{Status: status, Code: env.ID, Message: msg}
}

type pageLinks struct {
	Links struct {
		Pages struct {
			Next string `json:"next"`
		} `json:"pages"`
	} `json:"links"`
	Meta struct {
		Total int `json:"total"`
	} `json:"meta"`
}

// nextPage keeps only the path and query of the next link, so the token never goes to another host.
func nextPage(raw string) (string, url.Values, bool) {
	if raw == "" {
		return "", nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" {
		return "", nil, false
	}
	return u.Path, u.Query(), true
}

// collect walks every page of a list endpoint and decodes the array under key.
func collect[T any](ctx context.Context, c *Client, path string, q url.Values, key string) ([]T, error) {
	out := []T{}
	q = cloneQuery(q)
	q.Set("per_page", strconv.Itoa(perPage))
	for page := 0; page < maxPages; page++ {
		raw, err := c.get(ctx, path, q)
		if err != nil {
			return nil, err
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
		}
		var rows []T
		if err := json.Unmarshal(env[key], &rows); err != nil && len(env[key]) > 0 {
			return nil, &APIError{Status: http.StatusBadGateway, Message: "unreadable answer"}
		}
		out = append(out, rows...)
		var pl pageLinks
		_ = json.Unmarshal(raw, &pl)
		np, nq, ok := nextPage(pl.Links.Pages.Next)
		if !ok {
			return out, nil
		}
		path, q = np, nq
	}
	// A cut list would show wrong totals, so past the page cap the read fails instead.
	return nil, &APIError{Status: http.StatusBadGateway, Message: "list is larger than the hub reads"}
}

func cloneQuery(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// probe asks for one row of a list endpoint and returns the total the API reports.
func (c *Client) probe(ctx context.Context, path string) (int, error) {
	raw, err := c.get(ctx, path, url.Values{"per_page": {"1"}})
	if err != nil {
		return 0, err
	}
	var pl pageLinks
	_ = json.Unmarshal(raw, &pl)
	return pl.Meta.Total, nil
}

// accountStatus reads the account state; ErrForbidden means a scoped token cannot read it.
func (c *Client) accountStatus(ctx context.Context) (string, error) {
	raw, err := c.get(ctx, "/v2/account", nil)
	if err != nil {
		return "", err
	}
	var env struct {
		Account struct {
			Status string `json:"status"`
		} `json:"account"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Account.Status, nil
}
