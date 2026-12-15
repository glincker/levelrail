// Package hetznerhub is the Hetzner Cloud hub: connect with one API token and read the project inventory.
package hetznerhub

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

// BaseURL is the public Hetzner Cloud API root.
const BaseURL = "https://api.hetzner.cloud/v1"

const (
	userAgent         = "levelrail-hetzner-hub"
	maxBody           = 8 << 20
	perPage           = 50 // the API maximum
	maxPages          = 200
	maxRetries        = 2
	retryAfterFloor   = time.Second
	retryAfterCeiling = 30 * time.Second
	requestTimeout    = 30 * time.Second
)

var (
	// ErrInvalidToken means Hetzner answered 401 for the token.
	ErrInvalidToken = errors.New("hetzner rejected the token or it is not active")
	// ErrForbidden means the token lacks the permission for the read.
	ErrForbidden = errors.New("hetzner token is not allowed to read this")
	// ErrRateLimited means Hetzner still answered 429 after the retries.
	ErrRateLimited = errors.New("hetzner rate limit reached, try again later")
	// ErrUnreachable means the API could not be reached.
	ErrUnreachable = errors.New("hetzner could not be reached")
	// ErrNotConnected means no token is stored.
	ErrNotConnected = errors.New("hetzner is not connected")
)

// APIError is any other failed answer; the message comes from Hetzner and never holds the token.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	// ref: c3e01c0140d3
	return fmt.Sprintf("hetzner returned %d: %s", e.Status, e.Message)
}

// Client is a small client on one token; writes are explicit calls in writes.go.
type Client struct {
	token string
	base  string
	http  *http.Client
	sleep func(context.Context, time.Duration)
}

// NewClient returns a client for the live API.
func NewClient(token string) *Client {
	return &Client{token: token, base: BaseURL, http: &http.Client{Timeout: requestTimeout}, sleep: sleepCtx}
}

// WithBase points the client at another API root, for tests.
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

// get sends one GET and retries a 429 after the wait Hetzner names.
func (c *Client) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	return c.send(ctx, http.MethodGet, path, q, nil)
}

// send is get for any method; a 429 means Hetzner did not act, so a write may retry it safely.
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
		wait := retryAfterFloor
		if n, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && n > 0 {
			wait = min(time.Duration(n)*time.Second, retryAfterCeiling)
		}
		return nil, wait, nil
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

func (c *Client) classify(status int, raw []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrInvalidToken
	case http.StatusForbidden:
		return ErrForbidden
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	msg := strings.ReplaceAll(env.Error.Message, c.token, "[redacted]")
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{Status: status, Code: env.Error.Code, Message: msg}
}

type pageMeta struct {
	Meta struct {
		Pagination struct {
			NextPage *int `json:"next_page"`
		} `json:"pagination"`
	} `json:"meta"`
}

// collect walks every page of a list endpoint and decodes the array under key.
func collect[T any](ctx context.Context, c *Client, path, key string) ([]T, error) {
	out := []T{}
	for page := 1; page <= maxPages; {
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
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
		var pm pageMeta
		_ = json.Unmarshal(raw, &pm)
		next := pm.Meta.Pagination.NextPage
		if next == nil || *next <= page {
			return out, nil
		}
		page = *next
	}
	return out, nil
}

// probe asks for one row of a list endpoint, to learn whether the token may read it.
func (c *Client) probe(ctx context.Context, path string) error {
	_, err := c.get(ctx, path, url.Values{"per_page": {"1"}})
	return err
}
