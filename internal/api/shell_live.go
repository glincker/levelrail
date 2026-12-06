package api

import (
	"bytes"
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
)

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
	"/api/v1/nodes",
	"/api/v1/scheduled-maintenance?current=true",
	"/api/v1/security/emergency-lock",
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
	s.slowUntil[path] = s.clock().Add(d)
}

func (s *shellLive) handle(w http.ResponseWriter, r *http.Request) {
	// ref: 0c7eada46857
	out := shellLiveResponse{Entries: make(map[string]shellLiveEntry, len(shellLivePaths))}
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
		got := make([]*shellLiveEntry, len(shellLivePaths))
		var wg sync.WaitGroup
		for i, path := range shellLivePaths {
			// A path that just timed out is left to the client's own call, not started twice.
			if s.isSlow(path) {
				continue
			}
			wg.Go(func() {
				var timedOut bool
				got[i], timedOut = shellLiveReplay(s.inner, r, path, limit, maxBytes)
				if timedOut && r.Context().Err() == nil {
					s.markSlow(path, skip)
				}
			})
		}
		wg.Wait()
		for i, path := range shellLivePaths {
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
func shellLiveReplay(h http.Handler, r *http.Request, path string, limit time.Duration, maxBytes int) (entry *shellLiveEntry, timedOut bool) {
	status, header, body := replayGet(h, r, path, limit)
	if status == 0 {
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
