package api

import (
	"context"
	"fmt"
	"github.com/glincker/levelrail/internal/footprint"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// This file is the live-tailing counterpart to logs.go's
// handleQueryLogs: additive, not a replacement, per this task's own
// framing. handleQueryLogs answers "what did this app log in some past
// range," a request/response query over telemetry.DB's persisted store;
// handleLiveLogStream answers "what is this app logging right now," an
// SSE connection that stays open and pushes each line the instant
// LogCollector.StreamOne receives it from Docker (see
// internal/telemetry/broadcast.go's LogBroadcaster). Both read from the
// same resourceIDForApp(name) key (metrics.go), the identifier
// cmd/levelrail/main.go's log collector wiring already writes under.

// liveLogBackfillWindow bounds how far back handleLiveLogStream looks for
// context to show before switching to a live tail. Recent enough to be
// useful (what was this app doing right before this tab was opened,
// mirroring Coolify's own log panel opening on recent context instead of
// a blank screen), short enough that a container which has been logging
// for days doesn't turn "open the live log view" into "wait for the
// backfill query to scan a huge range" first. Paired with
// liveLogBackfillMaxLines below as a hard line-count cap regardless of
// window: QueryLogs itself has no LIMIT of its own, so a sufficiently
// chatty container could still produce an oversized burst within even
// this 5-minute window without that second cap.
const liveLogBackfillWindow = 5 * time.Minute

// liveLogBackfillWidenedWindows are tried in order when the recent window is
// empty, so a quiet container still shows its last output instead of a blank
// view. A chatty container returns from the first window and never widens.
var liveLogBackfillWidenedWindows = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// queryLiveBackfill returns the log entries to show before the live tail,
// widening the look-back only while nothing has been found.
func queryLiveBackfill(ctx context.Context, q TelemetryQuerier, resourceID string, now time.Time) ([]telemetry.LogEntry, error) {
	windows := append([]time.Duration{liveLogBackfillWindow}, liveLogBackfillWidenedWindows...)
	var entries []telemetry.LogEntry
	for _, w := range windows {
		var err error
		entries, err = q.QueryLogs(ctx, resourceID, now.Add(-w), now, "")
		if err != nil || len(entries) > 0 {
			return entries, err
		}
	}
	return entries, nil
}

// liveLogBackfillMaxLines caps the backfill burst to the most recent N
// lines within liveLogBackfillWindow, oldest first: the same "last
// 100-200 lines" order of magnitude Coolify's own log panel opens on,
// picked as a number large enough to give real scrollback context
// without ever making the initial SSE burst itself the slow part of
// opening this view.
const liveLogBackfillMaxLines = 200

// handleLiveLogStream streams one app's container logs over SSE, where ?tail
// limits the backfilled lines (positive number, capped at 200). See
// streamResourceLogs for the shared implementation and the
// backfill-to-live handoff this depends on.
func (rt *Router) handleLiveLogStream(w http.ResponseWriter, r *http.Request) {
	rt.streamResourceLogsWithStatus(w, r, rt.lookupAppResource, rt.currentAppContainerIDs, rt.appRunState, "live log stream", "app")
}

// liveLogStatusInterval is how often an open app log stream re-checks
// whether its container is running, sending event: status on a change.
const liveLogStatusInterval = 5 * time.Second

// EnvLogStreamPing tunes the keep-alive comment on quiet log streams, so an
// idle timeout in a proxy or tunnel does not cut them.
const EnvLogStreamPing = "APP_LOG_STREAM_PING_INTERVAL"

const defaultLogStreamPing = 15 * time.Second

func newLogPingTicker() *time.Ticker {
	return time.NewTicker(durationEnv(EnvLogStreamPing, defaultLogStreamPing))
}

func writeLogPing(w http.ResponseWriter, flusher http.Flusher) {
	_, _ = fmt.Fprint(w, ": ping\n\n")
	flusher.Flush()
}

// pingUntilDone holds a finished stream open until the client leaves.
func pingUntilDone(ctx context.Context, w http.ResponseWriter, flusher http.Flusher) {
	ping := newLogPingTicker()
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			writeLogPing(w, flusher)
		}
	}
}

// streamResourceLogs is the shared body behind handleLiveLogStream and
// handleLiveDatabaseLogStream (database_logs.go). 501 if either
// rt.telemetry (WithTelemetryQuerier) or rt.logBroadcaster
// (WithLogBroadcaster) isn't configured, since a live view needs both:
// the store for backfill, the broadcaster for everything after. opName
// and noun feed the log lines and 404 message so an app 404 reads
// "app not found" and a database 404 reads "database not found".
//
// The backfill-to-live handoff, and the gap it closes: Subscribe is
// called first, before the backfill query, and subscribeTime (the
// instant right after Subscribe returns) becomes an exclusive upper
// bound on what the backfill query is allowed to show (see
// trimBackfill). Getting this ordering backwards, querying first and
// subscribing second, would leave a real gap: any line
// LogCollector.StreamOne received in between those two steps would be
// published to no one (this handler wasn't subscribed yet) and might
// also not be in the store yet either (WriteLogBatch is batched, up to
// logBatchMaxWait behind real time), so it could be silently dropped,
// never shown at all. Subscribing first instead means every line from
// subscribeTime forward is guaranteed to arrive on the live channel,
// whether or not the backfill query's snapshot of the store happened to
// include it too; trimBackfill's cutoff at subscribeTime is what
// prevents that overlap from ever showing the same line twice. The
// honest remaining gap, deliberately not engineered away: a log line's
// own Timestamp (Docker's timestamp, or this collector's local clock
// fallback, see toLogEntry) could in principle be a few milliseconds
// behind the moment it was actually Published, so a line published in
// the same instant as subscribeTime could theoretically be timestamped
// just before it and get excluded from both the backfill cutoff and
// (having already been published) the live stream. This is a
// microsecond-scale race in practice, not a realistic operational
// concern, and is called out here rather than either quietly ignored or
// overclaimed as fully solved.
// liveLogRetryAfter is the seconds a refused client is told to wait.
const liveLogRetryAfter = "5"

// acquireLiveLogSlot takes one stream slot unless the live cap is reached; the caller releases it on disconnect.
func (rt *Router) acquireLiveLogSlot(ctx context.Context) bool {
	limit := int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyLogMaxLiveSubscribers))
	if rt.liveLogSlots.Add(1) > limit {
		rt.liveLogSlots.Add(-1)
		return false
	}
	return true
}

func (rt *Router) streamResourceLogs(w http.ResponseWriter, r *http.Request, lookup resourceLookup, currentLookup currentContainerLookup, opName, noun string) {
	rt.streamResourceLogsWithStatus(w, r, lookup, currentLookup, nil, opName, noun)
}

// streamResourceLogsWithStatus is streamResourceLogs plus, when runState is
// set, an event: status up front and on every change, and the stopped
// container's last output when nothing else is there to show.
func (rt *Router) streamResourceLogsWithStatus(w http.ResponseWriter, r *http.Request, lookup resourceLookup, currentLookup currentContainerLookup, runState runStateLookup, opName, noun string) {
	if rt.telemetry == nil || rt.logBroadcaster == nil {
		writeError(w, http.StatusNotImplemented, "live log streaming is not configured on this control plane")
		return
	}

	name := r.PathValue("name")

	resourceID, found, err := lookup(r.Context(), name)
	if !found && err == nil {
		writeError(w, http.StatusNotFound, noun+" not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: "+opName+": load "+noun+" failed", err, slog.String("name", name))
		return
	}

	maxLines := liveLogBackfillMaxLines
	if v := r.URL.Query().Get("tail"); v != "" {
		n, perr := strconv.Atoi(v)
		if perr != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "tail must be a positive number")
			return
		}
		maxLines = min(maxLines, n)
	}

	if !rt.acquireLiveLogSlot(r.Context()) {
		w.Header().Set("Retry-After", liveLogRetryAfter)
		writeError(w, http.StatusTooManyRequests, "too many live log streams open; retry later")
		return
	}
	defer rt.liveLogSlots.Add(-1)

	// Subscribe before querying backfill: see this function's own doc
	// comment for why that ordering, not the reverse, is what closes the
	// gap between "read what's already stored" and "start receiving
	// what's published from here on."
	live, takeDropped, unsubscribe := rt.logBroadcaster.SubscribeCounted(resourceID)
	defer unsubscribe()
	subscribeTime := time.Now()

	// Resolved once here, not per Subscribe: "current" is this resource's
	// property (its desired state and runtime placement), not this
	// connection's, but each connection gets its own filter instance
	// since admit's re-resolve caching (log_live_container.go) must not
	// leak across viewers who might open the stream at different moments
	// around a deploy cutover.
	containerFilter := newCurrentContainerFilter(r.Context(), currentLookup, name)

	entries, err := queryLiveBackfill(r.Context(), rt.telemetry, resourceID, subscribeTime)
	if err != nil {
		// Unlike handleQueryLogs, a partial result here isn't treated as
		// a soft warning: this is a small, bounded backfill read, not a
		// federated multi-node query where "some sources answered" is a
		// meaningful, common outcome (see handleQueryLogs's own
		// comment on that distinction). A failure here almost certainly
		// means the store itself is unhealthy, worth surfacing as a real
		// error rather than silently opening a live view with no
		// context.
		rt.internalError(w, "api: "+opName+": backfill query failed", err, slog.String("name", name))
		return
	}

	flusher, ok := rt.startLiveSSE(w, r)
	if !ok {
		rt.logger.Error("api: "+opName+": response writer does not support flushing", slog.String("name", name))
		return
	}
	defer footprint.Attribute("live-logs")()
	// See handleDeployLogStream's identical comment (deploy_attempts.go)
	// for why this unconditional comment line is written before anything
	// else: a zero-entries backfill (a freshly deployed, not-yet-noisy
	// app) would otherwise mean zero body bytes cross the wire until the
	// first live line, which some dev-proxy setups don't forward headers
	// for, leaving the frontend's connection badge stuck on
	// "Connecting..." even though the server is behaving correctly.
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	var status appRunStatus
	statusKnown := false
	if runState != nil {
		if status, statusKnown = runState(r.Context(), r.PathValue("name")); statusKnown {
			writeSSEStatus(w, status)
		}
	}
	masked := newMaskedSSE(w)
	shown := 0
	for _, e := range trimBackfill(entries, subscribeTime, maxLines) {
		// Backfill entries are processed through the same filter, in
		// timestamp order, as the live loop below: see
		// currentContainerFilter's own doc comment. No transition marker
		// here, only in the live loop, since a marker belongs at the
		// moment a viewer is watching the cutover happen, not scattered
		// through a recent-context replay.
		if show, _ := containerFilter.admit(r.Context(), e.ContainerID); !show {
			continue
		}
		masked.Write(sseLogEvent{Line: e.Message, Stream: e.Stream, At: eventAt(e.Timestamp)})
		shown++
	}
	if shown == 0 && statusKnown && !status.Running {
		for _, l := range rt.lastOutputLines(r.Context(), r.PathValue("name"), status) {
			masked.Write(sseLogEvent{Line: l.Message, Stream: l.Stream})
		}
	}
	// The held tail stays raw until the idle timer fires, so a multi-line secret that
	// straddles backfill and live lines is still caught.
	flusher.Flush()

	var statusTick <-chan time.Time
	if runState != nil {
		ticker := time.NewTicker(liveLogStatusInterval)
		defer ticker.Stop()
		statusTick = ticker.C
	}
	ping := newLogPingTicker()
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			writeLogPing(w, flusher)
		case <-masked.Idle():
			masked.Flush()
			flusher.Flush()
		case <-statusTick:
			if next, ok := runState(r.Context(), r.PathValue("name")); ok && (!statusKnown || !next.equal(status)) {
				status, statusKnown = next, true
				writeSSEStatus(w, status)
				flusher.Flush()
			}
		case entry, chOpen := <-live:
			if !chOpen {
				// LogBroadcaster never closes a subscriber channel on its
				// own (unlike deploylog.Recorder's Finish, it has no
				// per-resource lifecycle to end, see that type's own doc
				// comment): a channel this handler is reading only stops
				// being written to once unsubscribe (deferred above) runs,
				// which happens after this select loop returns, not
				// before. So this branch is unreachable in practice today,
				// handled anyway rather than assumed impossible, matching
				// serveLiveDeployLog's identically-shaped defensive case
				// for the same reason: an incorrect assumption about
				// channel lifecycle is exactly the kind of bug that's
				// cheap to guard against and expensive to debug blind.
				return
			}
			if n := takeDropped(); n > 0 {
				masked.WriteDirect(sseLogEvent{Line: skippedLinesMarker(n), Stream: "system"})
			}
			show, transitioned := containerFilter.admit(r.Context(), entry.ContainerID)
			if transitioned {
				masked.WriteDirect(sseLogEvent{Line: previousContainerTransitionLine, Stream: "system"})
				flusher.Flush()
			}
			if !show {
				continue
			}
			masked.Write(sseLogEvent{Line: entry.Message, Stream: entry.Stream, At: eventAt(entry.Timestamp)})
			flusher.Flush()
		}
	}
}

// trimBackfill drops any entry at or after cutoff (see
// handleLiveLogStream's own doc comment on why that boundary, not the
// full backfill window, is what actually prevents a duplicate line) and,
// if more than maxLines remain, keeps only the most recent maxLines of
// them, preserving their original oldest-first order.
func trimBackfill(entries []telemetry.LogEntry, cutoff time.Time, maxLines int) []telemetry.LogEntry {
	out := make([]telemetry.LogEntry, 0, len(entries))
	for _, e := range entries {
		if e.Timestamp.Before(cutoff) {
			out = append(out, e)
		}
	}
	if len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out
}
