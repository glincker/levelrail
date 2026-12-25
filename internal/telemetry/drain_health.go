package telemetry

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var errDrainCredential = errors.New("telemetry: log drain credential could not be read")

// DrainHealth is one drain's delivery record since it was last started. It lives in memory only.
type DrainHealth struct {
	LastSuccessAt time.Time
	LastErrorAt   time.Time
	// LastError is a fixed phrase, never the raw error, which can carry the target URL or a credential.
	LastError string
	// Failures counts failed batches in a row; DroppedLines counts the lines of failed batches.
	Failures     int
	DroppedLines int64
	// Broken is true while no sink can be built, so nothing is being sent at all.
	Broken bool
}

// Failing reports whether delivery has failed often enough to tell someone.
func (h DrainHealth) Failing(after int) bool {
	// ref: ea72818d02b0
	return h.Broken || (h.Failures > 0 && h.Failures >= after)
}

// drainState is owned by one forwarder run. A restarted drain gets a new one, so a late
// flush of the old configuration cannot mark the new one.
type drainState struct {
	mu sync.Mutex
	h  DrainHealth
}

func (s *drainState) snapshot() DrainHealth {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.h
}

func (s *drainState) sent(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h.LastSuccessAt, s.h.Failures, s.h.Broken = at, 0, false
}

func (s *drainState) failed(at time.Time, err error, lines int, broken bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h.LastErrorAt, s.h.LastError, s.h.Broken = at, drainReason(err), broken
	s.h.Failures++
	s.h.DroppedLines += int64(lines)
}

// Health returns the delivery record of one running drain.
func (f *DrainForwarder) Health(resourceID string) (DrainHealth, bool) {
	f.mu.Lock()
	s, ok := f.states[resourceID]
	f.mu.Unlock()
	if !ok {
		return DrainHealth{}, false
	}
	return s.snapshot(), true
}

func (f *DrainForwarder) newState(resourceID string) *drainState {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.states == nil {
		f.states = map[string]*drainState{}
	}
	s := &drainState{}
	f.states[resourceID] = s
	// Time while the drain was off must not become part of a hole.
	if gaps := f.gaps[resourceID]; len(gaps) > 0 {
		gaps[len(gaps)-1].open = false
	}
	return s
}

func (f *DrainForwarder) dropState(resourceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.states, resourceID)
}

var drainStatusPattern = regexp.MustCompile(`returned status (\d{3})`)

// drainReason turns a sink error into a phrase that is safe to show: no URL, header, token or response body.
func drainReason(err error) string {
	msg := err.Error()
	if m := drainStatusPattern.FindStringSubmatch(msg); m != nil {
		code, _ := strconv.Atoi(m[1])
		hint := ""
		switch {
		case code == 401 || code == 403:
			hint = ", so it refused the credential"
		case code == 404:
			hint = ", so the target path does not exist"
		case code == 429:
			hint = ", so it is rate limiting"
		case code >= 500:
			hint = ", so it has an error of its own"
		}
		return fmt.Sprintf("the receiver answered %d%s", code, hint)
	}
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.Is(err, errDrainCredential):
		return "the stored credential could not be read"
	case strings.Contains(msg, "drain rejected"):
		return "the receiver rejected documents, check the index and its mapping"
	case errors.As(err, &dnsErr):
		return "the target host name does not resolve"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "the target refused the connection"
	case errors.As(err, &certErr):
		return "the target TLS certificate is not trusted"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return "the target did not answer in time"
	case strings.Contains(msg, "requires a") || strings.Contains(msg, "not valid") || strings.Contains(msg, "syslog target"):
		return "the drain settings are incomplete or not valid"
	default:
		return "the target could not be reached"
	}
}

// safeDrainLogError drops the request URL, which may carry a token, before an error is logged.
func safeDrainLogError(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Op + " request: " + urlErr.Err.Error()
	}
	return err.Error()
}
