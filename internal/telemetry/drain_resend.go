package telemetry

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/bits"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LogSpan is a closed range of log times.
type LogSpan struct {
	From time.Time
	To   time.Time
}

// logCursor is the last line read, so lines with equal times are neither lost nor doubled.
type logCursor struct {
	ts, id int64
}

// CountLogSpan reports how many lines are stored in a span and the times of the first and last.
func (db *DB) CountLogSpan(ctx context.Context, resourceID string, span LogSpan) (n int64, first, last time.Time, err error) {
	// ref: ae610a5b4bbe
	var lo, hi sql.NullInt64
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*), MIN(ts), MAX(ts) FROM log_entries WHERE resource_id = ? AND ts BETWEEN ? AND ?
	`, resourceID, span.From.UnixNano(), span.To.UnixNano()).Scan(&n, &lo, &hi)
	if err != nil {
		return 0, time.Time{}, time.Time{}, fmt.Errorf("telemetry: count log span for %s: %w", resourceID, err)
	}
	if n > 0 {
		first, last = time.Unix(0, lo.Int64).UTC(), time.Unix(0, hi.Int64).UTC()
	}
	return n, first, last, nil
}

// readLogPage returns the oldest lines of a span after the cursor.
func (db *DB) readLogPage(ctx context.Context, resourceID string, span LogSpan, after logCursor, limit int) ([]LogEntry, logCursor, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, resource_id, container_id, stream, ts, message, structured, fields_json
		FROM log_entries
		WHERE resource_id = ? AND ts BETWEEN ? AND ? AND (ts > ? OR (ts = ? AND id > ?))
		ORDER BY ts, id
		LIMIT ?
	`, resourceID, span.From.UnixNano(), span.To.UnixNano(), after.ts, after.ts, after.id, limit)
	if err != nil {
		return nil, after, fmt.Errorf("telemetry: read log page for %s: %w", resourceID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []LogEntry
	for rows.Next() {
		var (
			e          LogEntry
			id, tsNano int64
			structured int
			fieldsJSON sql.NullString
		)
		if err := rows.Scan(&id, &e.ResourceID, &e.ContainerID, &e.Stream, &tsNano, &e.Message, &structured, &fieldsJSON); err != nil {
			return nil, after, fmt.Errorf("telemetry: scan log page row: %w", err)
		}
		e.Timestamp = time.Unix(0, tsNano).UTC()
		e.Structured = structured != 0
		e.FieldsJSON = fieldsJSON.String
		out = append(out, e)
		after = logCursor{ts: tsNano, id: id}
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("telemetry: iterate log page: %w", err)
	}
	return out, after, nil
}

// DrainLookup returns an app's saved drain; false when the app has none enabled.
type DrainLookup func(ctx context.Context, app string) (DrainConfig, bool, error)

// The states of a resend run.
const (
	ResendRunning = "running"
	ResendDone    = "done"
	ResendFailed  = "failed"
	ResendStopped = "stopped"
)

const (
	resendPageLines   = drainBatchMaxLines
	resendSendTimeout = 30 * time.Second
)

var (
	// ErrResendRunning is returned when the app already has a run.
	ErrResendRunning = errors.New("telemetry: a resend is already running for this app")
	// ErrResendNoDrain is returned when the app has no enabled drain.
	ErrResendNoDrain = errors.New("telemetry: the app has no enabled log drain")
	// ErrResendChanged is returned when the drain or the lines are no longer what the plan showed.
	ErrResendChanged = errors.New("telemetry: the log drain or the lines changed since the plan")
	// ErrResendNothing is returned when no stored line is left in the planned range.
	ErrResendNothing = errors.New("telemetry: no stored lines to send")
)

// ResendStatus is the progress of the latest run of one app. It never carries the target.
type ResendStatus struct {
	State string
	Sent  int64
	Total int64
	// Error is a fixed phrase, never the receiver's own error.
	Error string
	// ResumeSince is the time of the first line not sent, zero when nothing is left.
	ResumeSince time.Time
	Since       time.Time
	Until       time.Time
	// Revoked is true when the run ended because it was no longer allowed.
	Revoked    bool
	StartedAt  time.Time
	FinishedAt time.Time
}

// ResendRequest is one run of the range its plan id carries. Allowed is asked before every page and
// ends the run with its text; Done is told how the run ended.
type ResendRequest struct {
	App    string
	PlanID string
	// Floor is the oldest log time that may be sent now.
	Floor    time.Time
	MaxLines int
	Pause    time.Duration
	Allowed  func(context.Context) error
	Done     func(ResendStatus)
}

// ResendDestination is the saved drain as a plan may show it.
type ResendDestination struct {
	Type DrainSinkType
	// Host is empty when the target has none to parse; Web says it is an http or https URL.
	Host        string
	Web         bool
	Incarnation string
	cfg         DrainConfig
}

type resendRun struct {
	cancel      context.CancelFunc
	incarnation string
	status      ResendStatus
}

// DrainResender sends stored lines again to an app's saved drain, one run per app.
type DrainResender struct {
	base      context.Context
	forwarder *DrainForwarder
	db        *DB
	lookup    DrainLookup
	key       []byte

	mu   sync.Mutex
	runs map[string]*resendRun
	// sending counts the page sends still in a sink, per app.
	sending map[string]int
}

// NewDrainResender ties runs to base, so a shutdown ends them.
func NewDrainResender(base context.Context, forwarder *DrainForwarder, db *DB, lookup DrainLookup) *DrainResender {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return &DrainResender{base: base, forwarder: forwarder, db: db, lookup: lookup, key: key, runs: map[string]*resendRun{}, sending: map[string]int{}}
}

func drainResourceID(app string) string { return "service:" + app }

// Gaps returns the recorded holes of one life of an app.
func (r *DrainResender) Gaps(app, incarnation string, cutoff time.Time) []DrainGap {
	return r.forwarder.Gaps(drainResourceID(app), incarnation, cutoff)
}

// Count reports the stored lines of one span of an app.
func (r *DrainResender) Count(ctx context.Context, app string, span LogSpan) (int64, time.Time, time.Time, error) {
	return r.db.CountLogSpan(ctx, drainResourceID(app), span)
}

// Destination returns the saved drain of an app.
func (r *DrainResender) Destination(ctx context.Context, app string) (ResendDestination, error) {
	cfg, ok, err := r.lookup(ctx, app)
	if err != nil {
		return ResendDestination{}, err
	}
	if !ok {
		return ResendDestination{}, ErrResendNoDrain
	}
	host, web := drainHost(cfg.Target)
	return ResendDestination{Type: cfg.Type, Host: host, Web: web, Incarnation: cfg.Incarnation, cfg: cfg}, nil
}

// PlanID carries the planned spans and is keyed over them, the drain and the size of the line count,
// so a start sends what was shown and the id tells nothing about the target.
func (r *DrainResender) PlanID(dest ResendDestination, spans []LogSpan, lines int64) string {
	return r.planID(dest.cfg, spans, lines)
}

func (r *DrainResender) planID(cfg DrainConfig, spans []LogSpan, lines int64) string {
	parts := make([]string, 0, len(spans))
	for _, s := range spans {
		parts = append(parts, strconv.FormatInt(s.From.UnixNano(), 10)+"-"+strconv.FormatInt(s.To.UnixNano(), 10))
	}
	shown := strings.Join(parts, "_")
	mac := hmac.New(sha256.New, r.key)
	for _, v := range []string{cfg.ResourceID, cfg.Incarnation, string(cfg.Type), cfg.Target, cfg.Index, cfg.Username, cfg.HeaderName, shown, strconv.Itoa(bits.Len64(uint64(max(lines, 0))))} {
		_, _ = io.WriteString(mac, strconv.Quote(v))
	}
	return shown + "." + hex.EncodeToString(mac.Sum(nil)[:16])
}

// planSpans reads the spans of a plan id; only comparing the whole id proves they are ours.
func planSpans(planID string) ([]LogSpan, bool) {
	shown, _, ok := strings.Cut(planID, ".")
	// No plan has more spans than there can be holes, so a longer id costs no counting.
	if !ok || shown == "" || strings.Count(shown, "_") >= drainMaxGaps {
		return nil, false
	}
	var spans []LogSpan
	for _, part := range strings.Split(shown, "_") {
		a, b, ok := strings.Cut(part, "-")
		from, errFrom := strconv.ParseInt(a, 10, 64)
		to, errTo := strconv.ParseInt(b, 10, 64)
		if !ok || errFrom != nil || errTo != nil {
			return nil, false
		}
		spans = append(spans, LogSpan{From: time.Unix(0, from).UTC(), To: time.Unix(0, to).UTC()})
	}
	return spans, true
}

// drainHost returns only the host of a target that parses, since every other part can carry a credential.
func drainHost(target string) (host string, web bool) {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return "", false
	}
	return u.Host, u.Scheme == "http" || u.Scheme == "https"
}

// currentLocked returns the run of this life of the app, dropping one left by an earlier app of the name.
func (r *DrainResender) currentLocked(app, incarnation string) (*resendRun, bool) {
	run, ok := r.runs[app]
	if ok && run.incarnation != incarnation {
		run.cancel()
		delete(r.runs, app)
		return nil, false
	}
	return run, ok
}

// Status returns the latest run of an app.
func (r *DrainResender) Status(app, incarnation string) (ResendStatus, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.currentLocked(app, incarnation)
	if !ok {
		return ResendStatus{}, false
	}
	return run.status, true
}

// Stop cancels the running run of an app and reports whether there was one.
func (r *DrainResender) Stop(app, incarnation string) (ResendStatus, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.currentLocked(app, incarnation)
	if !ok || run.status.State != ResendRunning {
		return ResendStatus{}, false
	}
	run.cancel()
	return run.status, true
}

// Start begins a run of the planned range towards the saved drain.
func (r *DrainResender) Start(ctx context.Context, req ResendRequest) (ResendStatus, error) {
	cfg, ok, err := r.lookup(ctx, req.App)
	if err != nil {
		return ResendStatus{}, err
	}
	if !ok {
		return ResendStatus{}, ErrResendNoDrain
	}
	shown, ok := planSpans(req.PlanID)
	if !ok {
		return ResendStatus{}, ErrResendChanged
	}
	var lines int64
	for _, span := range shown {
		n, _, _, err := r.Count(ctx, req.App, span)
		if err != nil {
			return ResendStatus{}, err
		}
		lines += n
	}
	if !hmac.Equal([]byte(r.planID(cfg, shown, lines)), []byte(req.PlanID)) {
		return ResendStatus{}, ErrResendChanged
	}
	// Stored holes move to the floor the spans are clipped to, or what is sent could not clear them.
	r.Gaps(req.App, cfg.Incarnation, req.Floor)
	var spans []LogSpan
	var total int64
	for _, span := range shown {
		if span.From.Before(req.Floor) {
			span.From = req.Floor
		}
		if span.To.Before(span.From) {
			continue
		}
		n, _, _, err := r.Count(ctx, req.App, span)
		if err != nil {
			return ResendStatus{}, err
		}
		spans = append(spans, span)
		total += n
	}
	if total == 0 {
		return ResendStatus{}, ErrResendNothing
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	// A send stuck in a write outlives its run; another one must not pile up behind it.
	if run, ok := r.currentLocked(req.App, cfg.Incarnation); r.sending[req.App] > 0 || (ok && run.status.State == ResendRunning) {
		return ResendStatus{}, ErrResendRunning
	}
	runCtx, cancel := context.WithCancel(r.base)
	run := &resendRun{cancel: cancel, incarnation: cfg.Incarnation, status: ResendStatus{
		State: ResendRunning, Total: total, StartedAt: time.Now().UTC(),
		Since: spans[0].From, Until: spans[len(spans)-1].To,
	}}
	r.runs[req.App] = run
	go r.run(runCtx, run, cfg, spans, req)
	return run.status, nil
}

func (r *DrainResender) run(ctx context.Context, run *resendRun, cfg DrainConfig, spans []LogSpan, req ResendRequest) {
	defer run.cancel()
	resume, failure, revoked := r.send(ctx, run, cfg, spans, req)

	r.mu.Lock()
	run.status.State, run.status.ResumeSince, run.status.FinishedAt = ResendDone, resume, time.Now().UTC()
	switch {
	case ctx.Err() != nil:
		run.status.State = ResendStopped
	case failure != "":
		run.status.State, run.status.Error, run.status.Revoked = ResendFailed, failure, revoked
	}
	ended := run.status
	r.mu.Unlock()
	if req.Done != nil {
		req.Done(ended)
	}
}

// sendPage returns when ctx ends even if the sink is stuck in a write it cannot interrupt, as syslog can be.
func (r *DrainResender) sendPage(ctx context.Context, app string, sink DrainSink, page []LogEntry) error {
	ctx, cancel := context.WithTimeout(ctx, resendSendTimeout)
	defer cancel()
	done := make(chan error, 1)
	r.mu.Lock()
	r.sending[app]++
	r.mu.Unlock()
	go func() {
		err := sink.Send(ctx, page)
		r.mu.Lock()
		if r.sending[app]--; r.sending[app] == 0 {
			delete(r.sending, app)
		}
		r.mu.Unlock()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// send returns the time of the first line left unsent and, on failure, a phrase safe to show.
// It uses its own sink and never touches the live drain's health.
func (r *DrainResender) send(ctx context.Context, run *resendRun, cfg DrainConfig, spans []LogSpan, req ResendRequest) (resume time.Time, failure string, revoked bool) {
	sink, err := r.forwarder.NewSink(cfg)
	if err != nil {
		return spans[0].From, drainReason(err), false
	}
	if c, ok := sink.(io.Closer); ok {
		// Closing waits for a stuck write, so it must not hold the run.
		defer func() { go func() { _ = c.Close() }() }()
	}
	var sent int64
	for _, span := range spans {
		cursor := logCursor{ts: span.From.UnixNano() - 1}
		var spanSent int64
		resume = span.From
		// stop keeps only the unsent rest of this span as a hole, so running again continues.
		stop := func(failure string) (time.Time, string, bool) {
			r.forwarder.trimGaps(cfg.ResourceID, cfg.Incarnation, span.From, resume, spanSent)
			return resume, failure, false
		}
		for {
			page, next, err := r.db.readLogPage(ctx, cfg.ResourceID, span, cursor, resendPageLines)
			if err != nil {
				r.forwarder.logger.Error("telemetry: resend read failed", slog.String("app", req.App), slog.String("error", err.Error()))
				return stop("the stored lines could not be read")
			}
			if len(page) == 0 {
				break
			}
			resume = page[0].Timestamp
			if sent >= int64(req.MaxLines) {
				return stop("")
			}
			if sent > 0 {
				select {
				case <-ctx.Done():
					return stop("")
				case <-time.After(req.Pause):
				}
			}
			now, ok, err := r.lookup(ctx, req.App)
			if err != nil || !ok || now != cfg {
				return stop("the log drain was changed or removed, so nothing more is sent")
			}
			if err := req.Allowed(ctx); err != nil {
				at, why, _ := stop(err.Error())
				return at, why, true
			}
			if err := r.sendPage(ctx, req.App, sink, page); err != nil {
				r.forwarder.logger.Warn("telemetry: resend send failed", slog.String("app", req.App), slog.String("error", drainReason(err)))
				return stop(drainReason(err))
			}
			cursor = next
			sent += int64(len(page))
			spanSent += int64(len(page))
			r.mu.Lock()
			run.status.Sent = sent
			r.mu.Unlock()
		}
		r.forwarder.trimGaps(cfg.ResourceID, cfg.Incarnation, span.From, span.To.Add(1), spanSent)
	}
	return time.Time{}, "", false
}
