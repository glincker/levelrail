package k8srelay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// TokenSource returns the current service account token. It is called per
// request so rotated projected tokens are picked up.
type TokenSource func() (string, error)

// Handler enforces the policy and limits, forwards through an injected
// RoundTripper (the in-cluster client) and filters what comes back.
type Handler struct {
	policy   *Policy
	lim      Limits
	upstream http.RoundTripper
	token    TokenSource
	base     *url.URL
	sem      chan struct{}
	streams  chan struct{}
	bucket   *bucket
}

// NewHandler builds a handler. baseURL is the API server address the
// RoundTripper resolves, for example the in-cluster service URL.
func NewHandler(p *Policy, upstream http.RoundTripper, token TokenSource, baseURL string) (*Handler, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("k8srelay: invalid upstream base url")
	}
	if p == nil || upstream == nil || token == nil {
		return nil, errors.New("k8srelay: policy, upstream and token source are required")
	}
	return &Handler{
		policy: p, lim: p.lim, upstream: upstream, token: token,
		base:    &url.URL{Scheme: u.Scheme, Host: u.Host},
		sem:     make(chan struct{}, p.lim.MaxInflight),
		streams: make(chan struct{}, p.lim.MaxStreams),
		bucket:  newBucket(p.lim.RPS, p.lim.Burst, time.Now),
	}, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.bucket.allow() {
		writeStatus(w, http.StatusTooManyRequests, "relay_rate_limited")
		return
	}
	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	default:
		writeStatus(w, http.StatusTooManyRequests, "relay_busy")
		return
	}
	d, err := h.policy.Check(r)
	if err != nil {
		var de *DenyError
		if errors.As(err, &de) {
			writeStatus(w, http.StatusForbidden, de.Error())
		} else {
			writeStatus(w, http.StatusForbidden, "relay_denied:error")
		}
		return
	}
	if d.Stream {
		select {
		case h.streams <- struct{}{}:
			defer func() { <-h.streams }()
		default:
			writeStatus(w, http.StatusTooManyRequests, "relay_streams_busy")
			return
		}
	}
	var body []byte
	if d.Write {
		if r.ContentLength > h.lim.MaxRequestBytes {
			writeStatus(w, http.StatusRequestEntityTooLarge, "relay_request_too_large")
			return
		}
		// A slow sender must not hold an inflight slot: bound the whole body read.
		deadline := time.AfterFunc(h.lim.BodyReadTimeout, func() { _ = r.Body.Close() })
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(h.lim.BodyReadTimeout))
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, h.lim.MaxRequestBytes))
		deadline.Stop()
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeStatus(w, http.StatusRequestEntityTooLarge, "relay_request_too_large")
			} else {
				writeStatus(w, http.StatusRequestTimeout, "relay_request_timeout")
			}
			return
		}
		if err := h.policy.ValidateBody(d, r.Header.Get("Content-Type"), body); err != nil {
			writeStatus(w, http.StatusForbidden, err.Error())
			return
		}
	}
	tok, err := h.token()
	if err != nil || tok == "" {
		writeStatus(w, http.StatusBadGateway, "relay_no_credential")
		return
	}
	timeout := h.lim.RequestTimeout
	if d.Stream {
		timeout = h.lim.StreamMaxLifetime
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	req, err := h.upstreamRequest(ctx, d, body, r.Header.Get("Content-Type"), tok)
	if err != nil {
		writeStatus(w, http.StatusBadGateway, "api_unreachable")
		return
	}
	resp, err := h.upstream.RoundTrip(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeStatus(w, http.StatusGatewayTimeout, "relay_timeout")
			return
		}
		writeStatus(w, http.StatusBadGateway, "api_unreachable")
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 && resp.StatusCode < 400 {
		writeStatus(w, http.StatusBadGateway, "relay_upstream_status")
		return
	}
	if d.Stream && resp.StatusCode < 300 {
		h.stream(w, resp, d, cancel)
		return
	}
	h.buffered(w, resp, d)
}

func (h *Handler) upstreamRequest(ctx context.Context, d Decision, body []byte, ctype, tok string) (*http.Request, error) {
	u := *h.base
	u.Path = d.Target.Path()
	u.RawQuery = d.Query.Encode()
	var rd io.Reader
	if d.Write {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, d.Method, u.String(), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "levelrail-relay")
	if d.Verb == "log" {
		req.Header.Set("Accept", "text/plain")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if d.Write {
		req.Header.Set("Content-Type", ctype)
	}
	return req, nil
}

func (h *Handler) buffered(w http.ResponseWriter, resp *http.Response, d Decision) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, h.lim.MaxResponseBytes+1))
	if err != nil {
		writeStatus(w, http.StatusBadGateway, "api_unreachable")
		return
	}
	if int64(len(raw)) > h.lim.MaxResponseBytes {
		writeStatus(w, http.StatusBadGateway, "relay_response_too_large")
		return
	}
	// Any future secrets list or watch route must pass forceSecret here and in
	// the stream filter, because list items carry no kind of their own.
	var out []byte
	ctype := "application/json"
	if d.Verb == "log" {
		out = []byte(FilterText(string(raw)))
		ctype = "text/plain; charset=utf-8"
	} else if out, err = FilterJSON(raw, d.Target.Resource == "secrets"); err != nil {
		writeStatus(w, http.StatusBadGateway, "relay_response_filter")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.Itoa(len(out)))
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(out)
}

// stream passes a watch or log follow through line by line, ending it when
// no line arrives within the idle timeout.
func (h *Handler) stream(w http.ResponseWriter, resp *http.Response, d Decision, cancel context.CancelFunc) {
	idle := time.AfterFunc(h.lim.StreamIdleTimeout, cancel)
	defer idle.Stop()
	if d.Verb == "log" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(resp.StatusCode)
	rc := http.NewResponseController(w)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 4096), h.lim.MaxLineBytes)
	for sc.Scan() {
		idle.Reset(h.lim.StreamIdleTimeout)
		var line []byte
		if d.Verb == "log" {
			line = []byte(FilterText(sc.Text()))
		} else {
			// Watch events: secrets watch is denied by policy; if ever allowed, force secret mode.
			f, err := FilterJSON(sc.Bytes(), false)
			if err != nil {
				return
			}
			line = f
		}
		if _, err := w.Write(append(line, '\n')); err != nil {
			return
		}
		_ = rc.Flush()
	}
	err := sc.Err()
	// A canceled context is the normal end of a follow (idle or lifetime limit).
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	slog.Error("k8srelay: stream ended early", slog.String("verb", d.Verb), slog.String("error", err.Error()))
	if errors.Is(err, bufio.ErrTooLong) {
		writeLineTooLong(w, d.Verb)
		_ = rc.Flush()
	}
}

// writeLineTooLong tells the client the stream was cut, without any of the oversized line.
func writeLineTooLong(w io.Writer, verb string) {
	if verb == "log" {
		_, _ = io.WriteString(w, logTruncatedMarker+"\n")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "ERROR",
		"object": map[string]any{
			"kind": "Status", "apiVersion": "v1", "status": "Failure",
			"code": http.StatusBadGateway, "reason": "relay_line_too_large", "message": "relay_line_too_large",
		},
	})
}

const logTruncatedMarker = "[relay: log truncated, a line exceeded the size limit]"

func writeStatus(w http.ResponseWriter, code int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"kind": "Status", "apiVersion": "v1", "status": "Failure",
		"code": code, "reason": reason, "message": reason,
	})
}

type bucket struct {
	mu     sync.Mutex
	tokens float64
	burst  float64
	rate   float64
	last   time.Time
	now    func() time.Time
}

func newBucket(rate float64, burst int, now func() time.Time) *bucket {
	return &bucket{tokens: float64(burst), burst: float64(burst), rate: rate, last: now(), now: now}
}

func (b *bucket) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.now()
	b.tokens += t.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = t
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
