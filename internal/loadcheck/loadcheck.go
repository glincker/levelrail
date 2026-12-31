// Package loadcheck sends a short, capped run of GET requests to one address and
// says what came back. It never follows a redirect and dials only the address it was given.
package loadcheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Absolute ceilings; settings may only lower what a run does below these.
const (
	MaxRate        = 50
	MaxConcurrency = 10
	MaxDuration    = 60 * time.Second

	requestTimeout   = 5 * time.Second
	bodyLimit        = 1 << 20
	minSample        = 10
	failureShare     = 0.2
	consecutiveLimit = 5
)

// Stop reasons.
const (
	ReasonCompleted = "completed"
	ReasonErrors    = "stopped_on_errors"
	ReasonCancelled = "cancelled"
	// ReasonNotMeasured means only redirects came back, so the app was never measured.
	ReasonNotMeasured = "not_measured"
)

// Target is where requests go. Domain sets the Host header and TLS name; DialAddr is the only address dialed.
type Target struct {
	Scheme   string
	Domain   string
	DialAddr string
	// RootCAs, when set, replaces the system roots for the certificate check.
	RootCAs *x509.CertPool
	// Still, when set, is asked before each request; false ends the run as cancelled.
	Still func() bool
}

// URL is the address requested.
func (t Target) URL() string { return t.Scheme + "://" + t.Domain + "/" }

// Limits bounds one run.
type Limits struct {
	Rate        int           `json:"rate_per_second"`
	Concurrency int           `json:"concurrency"`
	Duration    time.Duration `json:"-"`
}

// Clamp keeps limits within the ceilings and at least 1.
func (l Limits) Clamp() Limits {
	// ref: f54077ff8bf9
	l.Rate = min(max(l.Rate, 1), MaxRate)
	l.Concurrency = min(max(l.Concurrency, 1), MaxConcurrency)
	l.Duration = min(max(l.Duration, time.Second), MaxDuration)
	return l
}

// Result is what a run saw. Failed counts no answer, 5xx and 429; Redirects (3xx) did not measure the app.
type Result struct {
	Reason      string  `json:"reason"`
	Sent        int     `json:"sent"`
	OK          int     `json:"ok"`
	ClientError int     `json:"client_errors"`
	Redirects   int     `json:"redirects"`
	Failed      int     `json:"failed"`
	P50MS       int64   `json:"p50_ms"`
	P95MS       int64   `json:"p95_ms"`
	MaxMS       int64   `json:"max_ms"`
	Seconds     float64 `json:"seconds"`
	Sentence    string  `json:"sentence"`
}

// NewClient dials only t.DialAddr, uses no proxy and returns redirects unfollowed.
func NewClient(t Target) *http.Client {
	dialer := &net.Dialer{Timeout: requestTimeout}
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, t.DialAddr)
			},
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, ServerName: t.Domain, RootCAs: t.RootCAs},
			TLSHandshakeTimeout: requestTimeout,
			MaxIdleConnsPerHost: MaxConcurrency,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type tally struct {
	mu          sync.Mutex
	res         Result
	latencies   []int64
	consecutive int
}

// add records one answer and reports whether the run should stop.
func (t *tally) add(status int, took time.Duration, err error) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.res.Sent++
	failed := err != nil || status >= http.StatusInternalServerError || status == http.StatusTooManyRequests
	switch {
	case failed:
		t.res.Failed++
		t.consecutive++
	case status >= http.StatusBadRequest:
		t.res.ClientError++
		t.consecutive = 0
	case status >= http.StatusMultipleChoices:
		t.res.Redirects++
		t.consecutive = 0
	default:
		t.res.OK++
		t.consecutive = 0
	}
	// A redirect's timing is the ingress or a gate, not the app.
	if err == nil && (status < http.StatusMultipleChoices || status >= http.StatusBadRequest) {
		t.latencies = append(t.latencies, took.Milliseconds())
	}
	return t.consecutive >= consecutiveLimit ||
		(t.res.Sent >= minSample && float64(t.res.Failed) > failureShare*float64(t.res.Sent))
}

// Run sends requests until the duration ends, too many fail, or ctx is cancelled.
func Run(ctx context.Context, client *http.Client, target Target, limits Limits) Result {
	limits = limits.Clamp()
	start := time.Now()
	window, cancelWindow := context.WithTimeout(ctx, limits.Duration)
	defer cancelWindow()
	// Requests in flight when the window ends finish; only cancel and errors abort them.
	reqCtx, abort := context.WithCancel(ctx)
	defer abort()
	stop, stopNow := context.WithCancel(window)
	defer stopNow()

	t := &tally{}
	var erroredOut, moved bool
	var once sync.Once
	var wg sync.WaitGroup
	slots := make(chan struct{}, limits.Concurrency)
	ticker := time.NewTicker(time.Second / time.Duration(limits.Rate))
	defer ticker.Stop()

	for stop.Err() == nil {
		if target.Still != nil && !target.Still() {
			moved = true
			abort()
			break
		}
		select {
		case slots <- struct{}{}:
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				status, took, err := send(reqCtx, client, target)
				if reqCtx.Err() != nil {
					return
				}
				if t.add(status, took, err) {
					once.Do(func() { erroredOut = true })
					stopNow()
					abort()
				}
			}()
		default:
		}
		select {
		case <-stop.Done():
		case <-ticker.C:
		}
	}
	wg.Wait()

	res := t.res
	switch {
	case erroredOut:
		res.Reason = ReasonErrors
	case moved || errors.Is(ctx.Err(), context.Canceled):
		res.Reason = ReasonCancelled
	case res.Redirects > 0 && res.OK == 0:
		res.Reason = ReasonNotMeasured
	default:
		res.Reason = ReasonCompleted
	}
	slices.Sort(t.latencies)
	res.P50MS, res.P95MS = percentile(t.latencies, 50), percentile(t.latencies, 95)
	res.MaxMS = percentile(t.latencies, 100)
	res.Seconds = time.Since(start).Round(100 * time.Millisecond).Seconds()
	res.Sentence = sentence(res, limits)
	return res
}

func send(ctx context.Context, client *http.Client, target Target) (int, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL(), nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "load-check")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, time.Since(start), err
	}
	defer func() { _ = resp.Body.Close() }()
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, bodyLimit))
	return resp.StatusCode, time.Since(start), err
}

func percentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[max((len(sorted)*p+99)/100-1, 0)]
}

func sentence(r Result, l Limits) string {
	if r.Sent == 0 {
		return "No request finished, so nothing can be said about the app."
	}
	if r.Redirects == r.Sent {
		return fmt.Sprintf("All %d requests were redirected, so the app itself was not measured.", r.Sent)
	}
	head := fmt.Sprintf("At up to %d requests a second, %d of %d requests were answered well", l.Rate, r.OK, r.Sent)
	if r.P95MS > 0 || r.OK > 0 {
		head += fmt.Sprintf(" and 95 in 100 answered within %d ms", r.P95MS)
	}
	switch {
	case r.Reason == ReasonErrors:
		head += fmt.Sprintf("; stopped early because %d failed", r.Failed)
	case r.Reason == ReasonCancelled:
		head += "; cancelled before the end"
	case r.Failed > 0:
		head += fmt.Sprintf("; %d failed", r.Failed)
	}
	if r.ClientError > 0 {
		head += fmt.Sprintf("; %d were refused with a 4xx status", r.ClientError)
	}
	if r.Redirects > 0 {
		head += fmt.Sprintf("; %d were redirected and did not measure the app", r.Redirects)
	}
	return head + "."
}
