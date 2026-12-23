package diagbundle

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultLogLines is how many recent log records the ring keeps.
const DefaultLogLines = 500

// Attribute keys whose values are copied into the bundle; every other attribute is dropped.
var logAttrAllow = map[string]bool{"app": true, "database": true, "name": true, "node": true, "node_id": true, "kind": true, "status": true, "method": true, "error": true, "err": true, "reason": true, "count": true, "duration": true, "version": true, "component": true, "stage": true, "port": true}

// Recent is filled by the control plane logger and read by the bundle.
var Recent = NewLogRing(envLogLines())

func envLogLines() int {
	// ref: 0719507a1ab6
	n, _ := strconv.Atoi(os.Getenv("APP_SYSTEM_DIAGNOSTICS_LOG_LINES"))
	return n
}

// LogRing holds the newest log lines of this process.
type LogRing struct {
	mu    sync.Mutex
	lines []string
	next  int
	size  int
}

// NewLogRing keeps at most size lines.
func NewLogRing(size int) *LogRing {
	if size < 1 {
		size = DefaultLogLines
	}
	return &LogRing{size: size}
}

func (r *LogRing) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) < r.size {
		r.lines = append(r.lines, line)
		return
	}
	r.lines[r.next] = line
	r.next = (r.next + 1) % r.size
}

// Text returns the kept lines, oldest first; empty when nothing was logged.
func (r *LogRing) Text() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) == 0 {
		return ""
	}
	return strings.Join(append(slices.Clone(r.lines[r.next:]), r.lines[:r.next]...), "\n") + "\n"
}

// Handler passes records to next and keeps an allowlisted copy in the ring.
func (r *LogRing) Handler(next slog.Handler) slog.Handler { return ringHandler{next: next, ring: r} }

type ringHandler struct {
	next  slog.Handler
	ring  *LogRing
	attrs []slog.Attr
}

func (h ringHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h ringHandler) Handle(ctx context.Context, rec slog.Record) error {
	entry := map[string]string{}
	keep := func(a slog.Attr) bool {
		if logAttrAllow[a.Key] {
			entry[a.Key] = RedactText(a.Value.Resolve().String())
		}
		return true
	}
	for _, a := range h.attrs {
		keep(a)
	}
	rec.Attrs(keep)
	entry["time"] = rec.Time.UTC().Format(time.RFC3339)
	entry["level"] = rec.Level.String()
	entry["msg"] = RedactText(rec.Message)
	if line, err := json.Marshal(entry); err == nil {
		h.ring.add(string(line))
	}
	return h.next.Handle(ctx, rec)
}

func (h ringHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return ringHandler{next: h.next.WithAttrs(as), ring: h.ring, attrs: append(slices.Clone(h.attrs), as...)}
}

func (h ringHandler) WithGroup(name string) slog.Handler {
	return ringHandler{next: h.next.WithGroup(name), ring: h.ring, attrs: h.attrs}
}
