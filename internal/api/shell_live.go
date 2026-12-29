package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	defaultShellLiveSectionTimeout = 2 * time.Second
	defaultShellLiveMaxEntryBytes  = 256 << 10
	defaultShellLiveSlowSkip       = 30 * time.Second
	defaultShellLiveBundleReplays  = 8
	defaultShellLiveTotalReplays   = 32
	// maxSlowEntries bounds slowUntil: one key per path, and app paths grow with apps.
	maxSlowEntries = 1024
)

// replayGate caps replays in flight across every bundle, so a burst of
// bundle calls queues at the door instead of piling up goroutines.
type replayGate struct {
	mu       sync.Mutex
	inflight int
	wake     chan struct{}
}

var liveReplayGate = &replayGate{wake: make(chan struct{})}

// acquire waits for a free slot under limit; false means ctx ended first.
func (g *replayGate) acquire(ctx context.Context, limit int) bool {
	for {
		g.mu.Lock()
		if g.inflight < limit {
			g.inflight++
			g.mu.Unlock()
			return true
		}
		wake := g.wake
		g.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return false
		}
	}
}

func (g *replayGate) release() {
	g.mu.Lock()
	g.inflight--
	close(g.wake)
	g.wake = make(chan struct{})
	g.mu.Unlock()
}

// shellLivePaths are the background GETs every dashboard page sends after
// first paint, spelled exactly as the web client requests them. The list is
// fixed server side; nothing in the request picks a path.
var shellLivePaths = []string{
	"/api/v1/announcements/banner",
	"/api/v1/apps?status=failing&limit=100",
	"/api/v1/attention/feed",
	"/api/v1/auth/2fa",
	"/api/v1/auth/device/activity",
	"/api/v1/auth/device/requests",
	"/api/v1/auth/my-credentials",
	"/api/v1/auth/passkeys",
	"/api/v1/certificates",
	"/api/v1/changelog",
	"/api/v1/deploy-approvals?status=pending",
	"/api/v1/deploys/failed?since=24h",
	"/api/v1/docker/health",
	"/api/v1/domains",
	"/api/v1/inbox/state",
	"/api/v1/inbox/unread-count",
	"/api/v1/inbox?limit=50",
	"/api/v1/me/onboarding",
	"/api/v1/me/preferences/layout",
	"/api/v1/me/preferences/ui-mode",
	"/api/v1/nodes",
	"/api/v1/scheduled-maintenance?current=true",
	"/api/v1/security/emergency-lock",
	"/api/v1/settings/runtime?keys=build.max_parallel,containers.log_max_files,containers.log_max_size_mb,footprint.gc_percent,footprint.memlimit_percent,ui.mode",
	"/api/v1/settings/vacation-freeze",
	"/api/v1/silences",
	"/api/v1/system/doctor",
	"/api/v1/updates",
	"/api/v1/updates/self-upgrade/attempts",
	"/api/v1/updates/self-upgrade/status",
	"/api/v1/users",
}

type shellLiveEntry struct {
	Status     int             `json:"status"`
	Body       json.RawMessage `json:"body"`
	TotalCount string          `json:"total_count,omitempty"`
}

type shellLiveResponse struct {
	Entries map[string]shellLiveEntry `json:"entries"`
}

// shellLive serves GET /api/v1/shell/live by replaying each fixed path as
// the caller through the full router chain, so every entry keeps its own gates.
type shellLive struct {
	inner    http.Handler
	timeout  func(*http.Request) time.Duration
	maxBytes func(*http.Request) int
	slowSkip func(*http.Request) time.Duration
	// bundleReplays and totalReplays cap replays in flight per call and process wide; nil uses the defaults.
	bundleReplays func(*http.Request) int
	totalReplays  func(*http.Request) int
	// paths names the fixed list for this request; nil means the shell list.
	paths func(*http.Request) []string

	// slowUntil remembers per path until when a timed out entry is left out.
	mu        sync.Mutex
	slowUntil map[string]time.Time
	now       func() time.Time
}

func (s *shellLive) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *shellLive) isSlow(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.slowUntil[path]
	if ok && !s.clock().Before(until) {
		delete(s.slowUntil, path)
		return false
	}
	return ok
}

func (s *shellLive) markSlow(path string, d time.Duration) {
	if d <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slowUntil == nil {
		s.slowUntil = map[string]time.Time{}
	}
	now := s.clock()
	if len(s.slowUntil) >= maxSlowEntries {
		for k, until := range s.slowUntil {
			if !now.Before(until) {
				delete(s.slowUntil, k)
			}
		}
		if len(s.slowUntil) >= maxSlowEntries {
			return
		}
	}
	s.slowUntil[path] = now.Add(d)
}

func (s *shellLive) handle(w http.ResponseWriter, r *http.Request) {
	// ref: 0c7eada46857
	list := shellLivePaths
	if s.paths != nil {
		list = s.paths(r)
	}
	out := shellLiveResponse{Entries: make(map[string]shellLiveEntry, len(list))}
	r = r.WithContext(withListSnapshot(r.Context()))
	if s.inner != nil {
		limit, maxBytes := defaultShellLiveSectionTimeout, defaultShellLiveMaxEntryBytes
		if s.timeout != nil {
			limit = s.timeout(r)
		}
		if s.maxBytes != nil {
			maxBytes = s.maxBytes(r)
		}
		skip := time.Duration(0)
		if s.slowSkip != nil {
			skip = s.slowSkip(r)
		}
		perCall, total := defaultShellLiveBundleReplays, defaultShellLiveTotalReplays
		if s.bundleReplays != nil {
			perCall = s.bundleReplays(r)
		}
		if s.totalReplays != nil {
			total = s.totalReplays(r)
		}
		// Past the client's wait nothing more is started; those entries go to the client's own calls.
		dispatch, stop := context.WithTimeout(r.Context(), runtimesettings.ShellLiveSectionTimeoutMax)
		defer stop()
		got := make([]*shellLiveEntry, len(list))
		sem := make(chan struct{}, max(perCall, 1))
		var wg sync.WaitGroup
		for i, path := range list {
			// A path that just timed out is left to the client's own call, not started twice.
			if s.isSlow(path) {
				continue
			}
			select {
			case sem <- struct{}{}:
			case <-dispatch.Done():
			}
			if dispatch.Err() != nil {
				break
			}
			if !liveReplayGate.acquire(dispatch, max(total, 1)) {
				<-sem
				break
			}
			wg.Go(func() {
				defer func() {
					liveReplayGate.release()
					<-sem
				}()
				var skipIt bool
				got[i], skipIt = shellLiveReplay(s.inner, r, path, limit, maxBytes)
				if skipIt && r.Context().Err() == nil {
					s.markSlow(path, skip)
				}
			})
		}
		wg.Wait()
		for i, path := range list {
			if got[i] != nil {
				out.Entries[path] = *got[i]
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Cookie, Authorization")
	writeJSON(w, http.StatusOK, out)
}

// shellLiveReplay keeps a 200 or a JSON 404 only. A 401, 403, timeout or
// error is left out so the real call reports it with its own status.
// skip is true for a timeout or an oversized body: both are not retried for a while.
func shellLiveReplay(h http.Handler, r *http.Request, path string, limit time.Duration, maxBytes int) (entry *shellLiveEntry, skip bool) {
	status, header, body, tooLarge := replayGetCapped(h, r, path, limit, maxBytes)
	if status == 0 || tooLarge {
		return nil, true
	}
	if status != http.StatusOK && status != http.StatusNotFound {
		return nil, false
	}
	if !strings.HasPrefix(header.Get("Content-Type"), "application/json") {
		return nil, false
	}
	body = bytes.TrimSpace(body)
	if len(body) > maxBytes || !json.Valid(body) {
		return nil, false
	}
	if slim, ok := shellLiveSlim[path]; ok && status == http.StatusOK {
		if cut, ok := slim(body); ok {
			body = cut
		}
	}
	return &shellLiveEntry{Status: status, Body: json.RawMessage(body), TotalCount: header.Get("X-Total-Count")}, false
}

func (rt *Router) shellLiveSectionTimeout(r *http.Request) time.Duration {
	if rt.runtimeSettings != nil {
		if d := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyShellLiveSectionTimeout); d > 0 {
			// A value stored before the ceiling existed must not outlast the client's wait.
			return min(d, runtimesettings.ShellLiveSectionTimeoutMax)
		}
	}
	return defaultShellLiveSectionTimeout
}

func (rt *Router) shellLiveSlowSkip(r *http.Request) time.Duration {
	if rt.runtimeSettings != nil {
		return rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyShellLiveSlowSkip)
	}
	return defaultShellLiveSlowSkip
}

func (rt *Router) shellLiveMaxEntryBytes(r *http.Request) int {
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyShellLiveMaxEntryBytes); n > 0 {
			return n
		}
	}
	return defaultShellLiveMaxEntryBytes
}

func (rt *Router) shellLiveBundleReplays(r *http.Request) int {
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyShellLiveBundleReplays); n > 0 {
			return n
		}
	}
	return defaultShellLiveBundleReplays
}

func (rt *Router) shellLiveTotalReplays(r *http.Request) int {
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyShellLiveTotalReplays); n > 0 {
			return n
		}
	}
	return defaultShellLiveTotalReplays
}
