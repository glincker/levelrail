package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	headerIdempotencyKey      = "Idempotency-Key"
	headerIdempotentReplayed  = "Idempotent-Replayed"
	idempotencyKeyMaxLen      = 255
	idempotencyBodyMaxBytes   = 8 << 20
	idempotencyResponseMax    = 1 << 20
	defaultIdempotencyHours   = 24
	idempotencyConflictDetail = "Idempotency-Key was already used with a different request body"
)

// IdempotencyStore caches responses of retried mutating calls.
type IdempotencyStore interface {
	GetIdempotencyRecord(ctx context.Context, principal, key string) (store.IdempotencyRecord, bool, error)
	PutIdempotencyRecord(ctx context.Context, rec store.IdempotencyRecord) error
	PruneIdempotencyRecords(ctx context.Context, cutoff time.Time) (int64, error)
}

// idempotencyClaimer is the optional store surface that lets a cost bearing route write an in flight record before its handler runs.
type idempotencyClaimer interface {
	ClaimIdempotencyRecord(ctx context.Context, rec store.IdempotencyRecord, cutoff time.Time) (bool, error)
	FinishIdempotencyRecord(ctx context.Context, rec store.IdempotencyRecord) error
	ReleaseIdempotencyRecord(ctx context.Context, principal, key string) error
}

// idempotencyRetention reads the live retention window.
func (rt *Router) idempotencyRetention(ctx context.Context) time.Duration {
	h := rt.tunableInt(ctx, runtimesettings.KeyProvisionIdempotencyHours, "APP_PROVISION_IDEMPOTENCY_RETENTION_HOURS", defaultIdempotencyHours)
	return time.Duration(h) * time.Hour
}

type recordingWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
	over   bool
}

func (w *recordingWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *recordingWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.body.Len()+len(p) > idempotencyResponseMax {
		w.over = true
	} else {
		w.body.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *recordingWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// idempotent replays the first response for a repeated Idempotency-Key from the same caller.
// Wrap the inner handler so the caller is already authenticated; requests without the header pass through.
func (rt *Router) idempotent(next http.HandlerFunc) http.HandlerFunc {
	return rt.idempotentWith(next, false)
}

// idempotentCost is idempotent for routes that spend money: an in flight record is written first and an unreadable record store refuses the call.
func (rt *Router) idempotentCost(next http.HandlerFunc) http.HandlerFunc {
	return rt.idempotentWith(next, true)
}

func (rt *Router) idempotentWith(next http.HandlerFunc, cost bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get(headerIdempotencyKey)
		if key == "" || rt.idempotency == nil {
			next(w, r)
			return
		}
		if len(key) > idempotencyKeyMaxLen {
			writeError(w, http.StatusBadRequest, "Idempotency-Key must be at most 255 characters")
			return
		}
		actorType, actorID, _, ok := rt.currentActor(r)
		if !ok {
			next(w, r)
			return
		}
		principal := actorType + ":" + actorID
		body, err := io.ReadAll(io.LimitReader(r.Body, idempotencyBodyMaxBytes+1))
		if err != nil || len(body) > idempotencyBodyMaxBytes {
			next(w, r)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		sum := sha256.Sum256(append([]byte(r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+"\n"), body...))
		bodyHash := hex.EncodeToString(sum[:])

		// Serialize same key calls in this process so a parallel duplicate waits and then replays instead of running twice.
		unlock := idempotencyKeyLocks.lock(principal + "\x00" + key)
		defer unlock()

		rec, found, err := rt.idempotency.GetIdempotencyRecord(r.Context(), principal, key)
		if err != nil {
			rt.logger.Warn("api: idempotency lookup failed", slog.String("error", err.Error()))
			if cost {
				writeError(w, http.StatusServiceUnavailable, "could not check the Idempotency-Key, retry shortly")
				return
			}
			next(w, r)
			return
		}
		retention := rt.idempotencyRetention(r.Context())
		if found && time.Since(rec.CreatedAt) < retention {
			if rec.BodyHash != bodyHash {
				writeError(w, http.StatusUnprocessableEntity, idempotencyConflictDetail)
				return
			}
			if rec.Status == store.IdempotencyStatusInFlight {
				writeError(w, http.StatusConflict, "a request with this Idempotency-Key is still in progress")
				return
			}
			if rec.ContentType != "" {
				w.Header().Set("Content-Type", rec.ContentType)
			}
			w.Header().Set(headerIdempotentReplayed, "true")
			w.WriteHeader(rec.Status)
			_, _ = w.Write(rec.Response)
			return
		}

		put := store.IdempotencyRecord{
			Principal: principal, Key: key, Route: r.Method + " " + r.URL.Path, BodyHash: bodyHash,
			Status: store.IdempotencyStatusInFlight, CreatedAt: time.Now(),
		}
		var claimer idempotencyClaimer
		if c, ok := rt.idempotency.(idempotencyClaimer); ok && cost {
			claimer = c
			inserted, cerr := c.ClaimIdempotencyRecord(r.Context(), put, time.Now().Add(-retention))
			if cerr != nil {
				rt.logger.Warn("api: idempotency claim failed", slog.String("error", cerr.Error()))
				writeError(w, http.StatusServiceUnavailable, "could not check the Idempotency-Key, retry shortly")
				return
			}
			if !inserted {
				writeError(w, http.StatusConflict, "a request with this Idempotency-Key is still in progress")
				return
			}
		}

		rw := &recordingWriter{ResponseWriter: w}
		var skip bool
		next(rw, r.WithContext(context.WithValue(r.Context(), idempotencySkipKey{}, &skip)))
		if skip || !idempotencyCacheable(rw.status) {
			if claimer != nil {
				_ = claimer.ReleaseIdempotencyRecord(context.WithoutCancel(r.Context()), principal, key)
			}
			return
		}
		put.Status, put.ContentType, put.Response, put.CreatedAt = rw.status, w.Header().Get("Content-Type"), rw.body.Bytes(), time.Now()
		if rw.over {
			if claimer != nil {
				put.Response = nil
				_ = claimer.FinishIdempotencyRecord(context.WithoutCancel(r.Context()), put)
			}
			return
		}
		if claimer != nil {
			if err := claimer.FinishIdempotencyRecord(context.WithoutCancel(r.Context()), put); err != nil {
				rt.logger.Warn("api: idempotency finish failed", slog.String("error", err.Error()))
			}
			return
		}
		if err := rt.idempotency.PutIdempotencyRecord(context.WithoutCancel(r.Context()), put); err != nil {
			rt.logger.Warn("api: idempotency store failed", slog.String("error", err.Error()))
		}
	}
}

var idempotencyKeyLocks = &keyedLocks{}

type idempotencySkipKey struct{}

// skipIdempotencyRecord keeps this response out of the replay store, for a
// not found that depends on state a retry may have changed.
func skipIdempotencyRecord(r *http.Request) {
	if p, ok := r.Context().Value(idempotencySkipKey{}).(*bool); ok {
		*p = true
	}
}

// idempotencyCacheable allows successes and permanent absences only. Refusals
// that depend on mutable state (423 freeze, 409 conflict, 412/428
// preconditions, 422 failed actions, 429, 5xx) must run again once the state
// changes, or a retry would silently do nothing.
func idempotencyCacheable(status int) bool {
	return (status >= 200 && status < 300) || status == http.StatusNotFound || status == http.StatusGone
}

// pruneIdempotency runs on the audit sweeper tick, so it adds no ticker of its own.
func (rt *Router) pruneIdempotency(ctx context.Context) {
	if rt.idempotency == nil {
		return
	}
	if _, err := rt.idempotency.PruneIdempotencyRecords(ctx, time.Now().Add(-rt.idempotencyRetention(ctx))); err != nil {
		rt.logger.Warn("api: idempotency prune failed", slog.String("error", err.Error()))
	}
}
