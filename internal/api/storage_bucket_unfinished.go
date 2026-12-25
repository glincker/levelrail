package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	unfinishedBodyLimit = 2 << 20
	// unfinishedMaxAgeSeconds keeps a huge request value from overflowing a duration.
	unfinishedMaxAgeSeconds = 100 * 365 * 24 * 60 * 60

	unfinishedRemoved = "removed"
	unfinishedSkipped = "skipped"
	unfinishedFailed  = "failed"
)

type bucketUnfinishedUpload struct {
	Key          string    `json:"key"`
	UploadID     string    `json:"upload_id"`
	Started      time.Time `json:"started"`
	LastActivity time.Time `json:"last_activity"`
	Bytes        int64     `json:"bytes"`
	SizeKnown    bool      `json:"size_known"`
	OldEnough    bool      `json:"old_enough"`
}

type bucketUnfinishedResource struct {
	Supported     bool                     `json:"supported"`
	Uploads       []bucketUnfinishedUpload `json:"uploads"`
	Bytes         int64                    `json:"bytes"`
	Truncated     bool                     `json:"truncated"`
	MinAgeSeconds int64                    `json:"min_age_seconds"`
}

type bucketUnfinishedRef struct {
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
}

type removeBucketUnfinishedRequest struct {
	OlderThanSeconds int64                 `json:"older_than_seconds"`
	Uploads          []bucketUnfinishedRef `json:"uploads"`
}

type bucketUnfinishedResult struct {
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
	Result   string `json:"result"`
	Reason   string `json:"reason,omitempty"`
}

type removeBucketUnfinishedResource struct {
	Removed int                      `json:"removed"`
	Results []bucketUnfinishedResult `json:"results"`
}

func (rt *Router) bucketUnfinishedLimits(ctx context.Context) (time.Duration, int) {
	// ref: 663fd0d0df95
	if rt.runtimeSettings == nil {
		return runtimesettings.BucketUnfinishedMinAgeDef, runtimesettings.BucketUnfinishedListMaxDef
	}
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBucketUnfinishedMinAge),
		rt.runtimeSettings.Int(ctx, runtimesettings.KeyBucketUnfinishedListMax)
}

// A shared bucket with no prefix would expose uploads that are not this bucket's.
func unfinishedScoped(b store.StorageBucket) bool { return b.Prefix != "" || b.BackendBucket != "" }

func unfinishedOldEnough(started time.Time, age time.Duration) bool {
	return !started.IsZero() && time.Since(started) >= age
}

// handleListBucketUnfinished lists uploads into a bucket that were started and never finished. Keys are relative to the bucket.
func (rt *Router) handleListBucketUnfinished(w http.ResponseWriter, r *http.Request) {
	d, b, ok := rt.loadBucketFor(w, r, AbilityReadSensitive)
	if !ok {
		return
	}
	minAge, limit := rt.bucketUnfinishedLimits(r.Context())
	res := bucketUnfinishedResource{Uploads: []bucketUnfinishedUpload{}, MinAgeSeconds: int64(minAge / time.Second)}
	if !unfinishedScoped(b) {
		writeJSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), bucketOpTimeout)
	defer cancel()
	client, ok := rt.bucketClient(ctx, w, d, b)
	if !ok {
		return
	}
	uploads, truncated, err := client.ListUnfinished(ctx, b.Prefix, limit)
	switch {
	case errors.Is(err, objectstore.ErrUnfinishedUnsupported):
		writeJSON(w, http.StatusOK, res)
		return
	case errors.Is(err, objectstore.ErrUnfinishedDenied):
		writeError(w, http.StatusConflict, "the storage credential of this bucket may not list unfinished uploads")
		return
	case err != nil:
		rt.internalError(w, "api: list unfinished uploads failed", err, slog.String("bucket_id", b.ID))
		return
	}
	res.Supported, res.Truncated = true, truncated
	for _, u := range uploads {
		res.Bytes += u.Bytes
		res.Uploads = append(res.Uploads, bucketUnfinishedUpload{
			Key: strings.TrimPrefix(u.Key, b.Prefix), UploadID: u.UploadID, Started: u.Started.UTC(),
			LastActivity: u.LastActivity().UTC(), Bytes: u.Bytes, SizeKnown: u.PartsKnown,
			OldEnough: u.PartsKnown && unfinishedOldEnough(u.LastActivity(), minAge),
		})
	}
	writeJSON(w, http.StatusOK, res)
}

// refuseAgentUnfinished stops agent tokens: these routes name no app, so the per app agent limits never see them.
func (rt *Router) refuseAgentUnfinished(w http.ResponseWriter, r *http.Request) bool {
	agent, err := rt.callerAgentToken(r)
	if err == nil && agent == nil && !rt.callerIsAgent(r) && agentNameFrom(r.Context()) == "" {
		return false
	}
	writeError(w, http.StatusForbidden, "agent tokens cannot remove unfinished uploads, ask a person to do it")
	return true
}

// handleRemoveBucketUnfinished removes the named unfinished uploads of a bucket, and only those.
func (rt *Router) handleRemoveBucketUnfinished(w http.ResponseWriter, r *http.Request) {
	if rt.refuseAgentUnfinished(w, r) {
		return
	}
	d, b, ok := rt.loadBucketFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	req, ok := decodeJSON[removeBucketUnfinishedRequest](w, r, unfinishedBodyLimit, decodeStrict())
	if !ok {
		return
	}
	minAge, limit := rt.bucketUnfinishedLimits(r.Context())
	age := minAge
	if req.OlderThanSeconds != 0 {
		if req.OlderThanSeconds < int64(minAge/time.Second) || req.OlderThanSeconds > unfinishedMaxAgeSeconds {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("older_than_seconds must be at least %d, the minimum age set on this server", int64(minAge/time.Second)))
			return
		}
		age = time.Duration(req.OlderThanSeconds) * time.Second
	}
	if len(req.Uploads) == 0 || len(req.Uploads) > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("name between 1 and %d uploads to remove", limit))
		return
	}
	if !unfinishedScoped(b) {
		writeError(w, http.StatusNotImplemented, "removing unfinished uploads is not supported here")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), bucketOpTimeout)
	defer cancel()
	client, ok := rt.bucketClient(ctx, w, d, b)
	if !ok {
		return
	}
	// The audit row of a removal must survive a client that hangs up.
	audit := r.WithContext(context.WithoutCancel(r.Context()))
	out := removeBucketUnfinishedResource{Results: make([]bucketUnfinishedResult, 0, len(req.Uploads))}
	stopped := false
	for _, ref := range req.Uploads {
		item := bucketUnfinishedResult{Key: ref.Key, UploadID: ref.UploadID, Result: unfinishedSkipped, Reason: "stopped"}
		attempted := false
		if !stopped && ctx.Err() == nil {
			item.Result, item.Reason, attempted, stopped = rt.removeOneUnfinished(ctx, client, b, ref, age)
		}
		if attempted && item.Result == unfinishedFailed {
			rt.auditStorage(audit, "storage_bucket.unfinished_upload_remove_attempted", http.StatusBadGateway, map[string]string{
				"bucket_id": b.ID, "name": b.Name, "object_key": ref.Key, "upload_id": ref.UploadID, "reason": item.Reason,
			})
		}
		if item.Result == unfinishedRemoved {
			out.Removed++
			rt.auditStorage(audit, "storage_bucket.unfinished_upload_removed", http.StatusOK, map[string]string{
				"bucket_id": b.ID, "name": b.Name, "object_key": ref.Key, "upload_id": ref.UploadID,
			})
		}
		out.Results = append(out.Results, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// removeOneUnfinished reads the upload and its parts again right before aborting it. attempted means
// the abort was sent; stop ends the whole run.
func (rt *Router) removeOneUnfinished(ctx context.Context, client *objectstore.Client, b store.StorageBucket, ref bucketUnfinishedRef, age time.Duration) (result, reason string, attempted, stop bool) {
	// Dot segments could be folded by a proxy into a path outside the bucket prefix.
	segments := strings.Split(ref.Key, "/")
	if ref.Key == "" || ref.UploadID == "" || slices.Contains(segments, "..") || slices.Contains(segments, ".") {
		return unfinishedSkipped, "unsafe_key", false, false
	}
	key := b.Prefix + ref.Key
	found, err := client.FindUnfinished(ctx, key, ref.UploadID)
	if err == nil {
		switch {
		case !strings.HasPrefix(found.Key, b.Prefix):
			return unfinishedSkipped, "unsafe_key", false, false
		case !found.PartsKnown:
			return unfinishedSkipped, "activity_unknown", false, false
		case !unfinishedOldEnough(found.LastActivity(), age):
			return unfinishedSkipped, "too_young", false, false
		}
		attempted = true
		err = client.AbortUnfinished(ctx, found.Key, found.UploadID)
	}
	switch {
	case err == nil:
		return unfinishedRemoved, "", attempted, false
	case errors.Is(err, objectstore.ErrUploadGone):
		return unfinishedSkipped, "gone", attempted, false
	case errors.Is(err, objectstore.ErrUnfinishedDenied):
		return unfinishedFailed, "permission", attempted, true
	case errors.Is(err, objectstore.ErrUnfinishedUnsupported):
		return unfinishedFailed, "unsupported", attempted, true
	}
	rt.logger.Warn("api: remove unfinished upload failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
	return unfinishedFailed, "error", attempted, false
}
