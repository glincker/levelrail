package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/kit/semver"
)

// mirrorHealth is one fallback mirror's answer to a read-only listing probe.
type mirrorHealth struct {
	Entry     string `json:"entry"`
	OK        bool   `json:"ok"`
	Tag       string `json:"tag,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	Behind    bool   `json:"behind"`
	Error     string `json:"error,omitempty"`
}

// probeMirrors asks every entry for its newest tag and marks the ones that lag the
// best answer, so a stale mirror is visible before an update needs it.
func probeMirrors(ctx context.Context, entries []string, channel string, timeout time.Duration) []mirrorHealth {
	// ref: 42c2554099f1
	// ref: 3e7c1b9a4d02
	out := make([]mirrorHealth, 0, len(entries))
	for _, e := range entries {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		found, err := discoverMirror(cctx, e, channel)
		cancel()
		row := mirrorHealth{Entry: e, LatencyMS: time.Since(start).Milliseconds()}
		if err != nil {
			row.Error = err.Error()
		} else {
			row.OK, row.Tag = true, found.Tag
		}
		out = append(out, row)
	}
	best := ""
	for _, r := range out {
		if !r.OK {
			continue
		}
		if best == "" {
			best = r.Tag
		} else if cmp, ok := semver.Compare(r.Tag, best); ok && cmp > 0 {
			best = r.Tag
		}
	}
	for i := range out {
		if cmp, ok := semver.Compare(out[i].Tag, best); out[i].OK && ok && cmp < 0 {
			out[i].Behind = true
		}
	}
	return out
}

// handleSystemMirrors handles GET /api/v1/system/mirrors.
func (rt *Router) handleSystemMirrors(w http.ResponseWriter, r *http.Request) {
	channel := rt.currentUpdateChannel(r.Context())
	timeout := envDurationOr("LEVELRAIL_MIRROR_PROBE_TIMEOUT", 8*time.Second)
	writeJSON(w, http.StatusOK, map[string]any{
		"channel": channel,
		"mirrors": probeMirrors(r.Context(), rt.fallbackMirrorEntries(r.Context()), channel, timeout),
	})
}
