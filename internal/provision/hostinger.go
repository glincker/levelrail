package provision

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/httpx"
)

const (
	hostingerBaseURL        = "https://developers.hostinger.com"
	hostingerRequestTimeout = 30 * time.Second
	hostingerPollInterval   = 2 * time.Second
	hostingerPollMax        = 90 * time.Second
	hostingerMessageMax     = 200
)

// RateLimitError carries the wait Hostinger asked for on a 429. It is reached
// with errors.As through an error that also matches ErrInstanceThrottled.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "provision: hostinger rate limit reached" }

// Hostinger talks to the Hostinger VPS API (bearer token, no SDK). It manages
// machines that already exist; it does not create them.
type Hostinger struct {
	base  string
	token string
	http  *http.Client
	sleep func(context.Context, time.Duration) error
	// pollEvery and pollMax bound how long a power action is followed.
	pollEvery time.Duration
	pollMax   time.Duration
}

// HostingerOption tunes a Hostinger client.
type HostingerOption func(*Hostinger)

// WithHostingerPoll sets the action polling interval and its upper bound.
func WithHostingerPoll(every, limit time.Duration) HostingerOption {
	// ref: 9ee75c30ced3
	return func(h *Hostinger) { h.pollEvery, h.pollMax = every, limit }
}

// WithHostingerHTTPClient replaces the HTTP client, for tests.
func WithHostingerHTTPClient(c *http.Client) HostingerOption {
	return func(h *Hostinger) { h.http = c }
}

// NewHostinger returns a client for baseURL (empty means the public API).
func NewHostinger(baseURL, token string, opts ...HostingerOption) *Hostinger {
	if baseURL == "" {
		baseURL = hostingerBaseURL
	}
	h := &Hostinger{
		base: strings.TrimRight(baseURL, "/"), token: token,
		http: httpx.NewClient(hostingerRequestTimeout), sleep: contextSleep,
		pollEvery: hostingerPollInterval, pollMax: hostingerPollMax,
	}
	// A redirect would carry the bearer token to another host.
	h.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, o := range opts {
		o(h)
	}
	return h
}

// hostingerStatusText is the only provider-independent wording an error carries.
var hostingerStatusText = map[int]string{
	http.StatusUnauthorized:        "the token was rejected",
	http.StatusForbidden:           "the token may not do this",
	http.StatusNotFound:            "not found",
	http.StatusConflict:            "the machine is busy",
	http.StatusLocked:              "the machine is locked",
	http.StatusTooManyRequests:     "rate limit reached",
	http.StatusInternalServerError: "provider error",
	http.StatusBadGateway:          "provider error",
	http.StatusServiceUnavailable:  "provider unavailable",
}

func (h *Hostinger) apiError(status int, body []byte) *ProviderError {
	text := hostingerStatusText[status]
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		var e struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		msg := e.Message
		if msg == "" {
			msg = e.Error
		}
		text = h.redact(msg)
		if len(text) > hostingerMessageMax {
			text = text[:hostingerMessageMax]
		}
	}
	if text == "" {
		text = "request failed"
	}
	return &ProviderError{Status: status, Body: text}
}

func (h *Hostinger) redact(s string) string {
	if h.token != "" {
		s = strings.ReplaceAll(s, h.token, "[redacted]")
	}
	return s
}

// do sends one request. A 429 is not retried here: it returns a throttled
// error carrying Retry-After so the caller's loop decides.
func (h *Hostinger) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("provision: hostinger encode request: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, h.base+path, bytes.NewReader(payload))
	if err != nil {
		return errors.New("provision: hostinger build request failed")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("provision: hostinger request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body)
	if err != nil {
		return errors.New("provision: hostinger response unreadable")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := time.Duration(0)
		if secs, convErr := strconv.Atoi(resp.Header.Get("Retry-After")); convErr == nil && secs > 0 {
			wait = time.Duration(secs) * time.Second
		}
		return classify(ErrInstanceThrottled, "", errors.Join(h.apiError(resp.StatusCode, raw), &RateLimitError{RetryAfter: wait}))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return classifyHTTPInstance(h.apiError(resp.StatusCode, raw), false)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return errors.New("provision: hostinger response is not valid JSON")
		}
	}
	return nil
}

// Verify checks the token with a cheap read.
func (h *Hostinger) Verify(ctx context.Context) error {
	var dcs []json.RawMessage
	return h.do(ctx, http.MethodGet, "/api/vps/v1/data-centers", nil, &dcs)
}
