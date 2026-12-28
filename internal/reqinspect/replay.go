package reqinspect

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ReplayHeader marks a replayed request so the app and the ingress can tell it apart.
const ReplayHeader = "X-Request-Replay"

var (
	// ErrTruncated means the body was not captured whole, so a replay would differ.
	ErrTruncated = errors.New("the body of this request was not captured whole, it cannot be replayed")
	// ErrRejected means the ingress turned the request away before the app.
	ErrRejected = errors.New("the ingress answered this request itself and it never reached the app, it cannot be replayed")
	// ErrUpgrade means the request switched protocols.
	ErrUpgrade = errors.New("upgrade requests such as websockets cannot be replayed")
	// ErrTarget means the original hostname can no longer be reached as this app.
	ErrTarget = errors.New("the captured hostname is not served by this app anymore")
)

// ReplayResult is the masked outcome of resending one request.
type ReplayResult struct {
	Status     int                 `json:"status"`
	DurationMs float64             `json:"duration_ms"`
	Headers    map[string][]string `json:"headers"`
	Body       string              `json:"body,omitempty"`
	BodyNote   string              `json:"body_note,omitempty"`
	Truncated  bool                `json:"body_truncated"`
	// OmittedHeaders names the sign-in headers of the original left out of this replay.
	OmittedHeaders []string `json:"omitted_headers,omitempty"`
}

// replayWithheld is only resent when the replay credentials setting is on.
var replayWithheld = []string{"Authorization", "Cookie"}

var replayDropped = []string{
	"Connection", "Keep-Alive", "Proxy-Connection", "Proxy-Authorization", "Transfer-Encoding", "Upgrade", "Te", "Trailer",
	"Content-Length", "Accept-Encoding", "Expect", "Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
	"X-Request-Id", ReplayHeader,
	// A replay comes from this server, so it must not claim the original visitor's address.
	"X-Real-Ip", "Cf-Connecting-Ip", "True-Client-Ip", "X-Client-Ip", "Fastly-Client-Ip", "X-Cluster-Client-Ip", "X-Original-Forwarded-For",
}

func (r *Record) replayRefusal() error {
	// ref: 7303d614a092
	switch {
	case r.Upgrade:
		return ErrUpgrade
	case r.Rejected:
		return ErrRejected
	case r.Truncated:
		return ErrTruncated
	case r.local == "":
		return ErrTarget
	}
	return nil
}

// Replaying reports whether any replay is in flight, so the request path can skip the check.
func (s *Store) Replaying() bool { return s.replaying.Load() > 0 }

// hopMark lets a split-test hop carry an already checked replay; apps never see it.
var hopMark = rand.Text()

// HopMark returns the marker for an internal hop of a checked replay.
func HopMark() string { return hopMark }

// ReplayAllowed is false when a replay reached another app's route, for example after a domain moved.
// A marker this process did not issue is dropped, so a client cannot pass itself off as a replay.
func (s *Store) ReplayAllowed(r *http.Request, owner string) bool {
	nonce := r.Header.Get(ReplayHeader)
	if nonce == "" {
		return true
	}
	if nonce == hopMark {
		r.Header.Set(ReplayHeader, "1")
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, pending := s.replays[nonce]
	if !pending {
		r.Header.Del(ReplayHeader)
		return true
	}
	return app == owner
}

// Replay resends a captured request through the ingress listener that first received it.
// The target comes only from the record, and ownerOf must still map its route to app.
func (s *Store) Replay(ctx context.Context, app, id string, ownerOf func(host string) string, clientIPHeaders ...string) (ReplayResult, error) {
	rec, err := s.Get(ctx, app, id)
	if err != nil {
		return ReplayResult{}, err
	}
	if err := rec.replayRefusal(); err != nil {
		return ReplayResult{}, err
	}
	host := hostOnly(rec.Host)
	if other := ownerOf(host); ownerOf(rec.routeKey) != app || (other != "" && other != app) {
		return ReplayResult{}, ErrTarget
	}
	return s.send(ctx, app, rec, nil, clientIPHeaders)
}

// send dials the listener of rec with its headers filtered. owner is the app the
// hop may reach; auth, when set, adds the server's own credentials afterwards.
func (s *Store) send(ctx context.Context, owner string, rec *Record, auth func(http.Header), clientIPHeaders []string) (ReplayResult, error) {
	host := hostOnly(rec.Host)
	addr, err := listenerAddr(rec.local)
	if err != nil {
		return ReplayResult{}, err
	}
	lim := s.limits(ctx)
	ctx, cancel := context.WithTimeout(ctx, lim.ReplayTimeout)
	defer cancel()

	target := url.URL{Scheme: "http", Host: addr, Path: rec.Path, RawPath: rec.RawPath, RawQuery: rec.RawQuery}
	transport := &http.Transport{DisableKeepAlives: true}
	if rec.TLS {
		target.Scheme = "https"
		// The hop dials our own listener by address, whose certificate may be internal.
		transport.TLSClientConfig = &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // same-process hop
	}
	req, err := http.NewRequestWithContext(ctx, rec.Method, target.String(), bytes.NewReader(rec.Body))
	if err != nil {
		return ReplayResult{}, fmt.Errorf("reqinspect: build replay: %w", err)
	}
	req.Host = rec.Host
	req.Header = rec.Header.Clone()
	for _, v := range rec.Header.Values("Connection") {
		for name := range strings.SplitSeq(v, ",") {
			req.Header.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range slices.Concat(replayDropped, clientIPHeaders) {
		req.Header.Del(name)
	}
	var omitted []string
	if !lim.ReplayCredentials {
		for _, name := range replayWithheld {
			if req.Header.Get(name) != "" {
				omitted = append(omitted, name)
			}
			req.Header.Del(name)
		}
	}
	if rec.Header.Get("Proxy-Authorization") != "" {
		omitted = append(omitted, "Proxy-Authorization")
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "")
	}
	if auth != nil {
		auth(req.Header)
	}
	nonce, release, err := s.registerReplay(owner)
	if err != nil {
		return ReplayResult{}, err
	}
	defer release()
	req.Header.Set(ReplayHeader, nonce)

	start := time.Now()
	// RoundTrip never follows redirects, so the answer cannot send the hop elsewhere.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		// The transport error can quote the unmasked URL.
		return ReplayResult{}, errors.New("replay failed: " + maskText(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, lim.ReplayMaxBytes+1))
	out := ReplayResult{Status: resp.StatusCode, DurationMs: float64(time.Since(start)) / float64(time.Millisecond), Headers: maskHeaders(resp.Header), OmittedHeaders: omitted}
	if int64(len(body)) > lim.ReplayMaxBytes {
		body, out.Truncated = body[:lim.ReplayMaxBytes], true
	}
	if readErr != nil {
		out.Truncated = true
	}
	out.Body, out.BodyNote = maskBody(resp.Header, body, out.Truncated)
	if len(body) == 0 && out.Truncated {
		out.BodyNote = "response body was not read"
	}
	return out, nil
}

func (s *Store) registerReplay(app string) (nonce string, release func(), err error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("reqinspect: replay id: %w", err)
	}
	nonce = hex.EncodeToString(raw)
	s.mu.Lock()
	s.replays[nonce] = app
	s.mu.Unlock()
	s.replaying.Add(1)
	return nonce, func() {
		s.mu.Lock()
		delete(s.replays, nonce)
		s.mu.Unlock()
		s.replaying.Add(-1)
	}, nil
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		hostport = h
	}
	return strings.ToLower(strings.TrimSuffix(hostport, "."))
}

// listenerAddr turns the recorded local address into a dialable one.
func listenerAddr(local string) (string, error) {
	h, port, err := net.SplitHostPort(local)
	if err != nil {
		return "", ErrTarget
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsUnspecified() {
		h = "127.0.0.1"
	}
	return net.JoinHostPort(h, port), nil
}
