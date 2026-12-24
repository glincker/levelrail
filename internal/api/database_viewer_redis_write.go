package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// redisWriteEscapeFactor covers JSON escaping, at most six bytes for one.
const redisWriteEscapeFactor = 6

type redisWriteRequest struct {
	Action     string `json:"action"`
	Key        string `json:"key"`
	TTLSeconds int64  `json:"ttl_seconds,omitempty"`
	Value      string `json:"value,omitempty"`
	// Expected is the value the caller was shown; set refuses when it differs.
	Expected string `json:"expected,omitempty"`
	// Confirm must equal the database name.
	Confirm string `json:"confirm"`
}

type redisWriteResponse struct {
	Action string `json:"action"`
	Key    string `json:"key"`
}

// handleRedisWrite deletes one Redis key, sets or clears its expiry, or
// replaces a text value. It needs root and the database name, like query/write.
func (rt *Router) handleRedisWrite(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, true)
	if !ok {
		return
	}
	var req redisWriteRequest
	// Key, value and expected are each at most one cell.
	r.Body = http.MaxBytesReader(w, r.Body, int64(3*redisWriteEscapeFactor*target.Limits.MaxCellBytes+queryBodyMargin))
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Confirm != desired.Name {
		writeError(w, http.StatusBadRequest, "confirm must equal the database name to change a key")
		return
	}
	switch req.Action {
	case dbviewer.RedisWriteDelete, dbviewer.RedisWriteExpire, dbviewer.RedisWritePersist, dbviewer.RedisWriteSet:
	default:
		// Refused before the audit note, which would store the raw text.
		writeError(w, http.StatusBadRequest, "action must be delete, expire, persist or set")
		return
	}
	// Key names can hold secrets, so the trail gets the action and a hash.
	sum := sha256.Sum256([]byte(req.Action + "\x00" + req.Key))
	fingerprint := hex.EncodeToString(sum[:8])
	noteStatement(r, fingerprint, "redis "+req.Action, 0)

	err := target.WriteKey(r.Context(), dbviewer.RedisWrite{
		Action: req.Action, Key: req.Key, TTLSeconds: req.TTLSeconds, Value: req.Value, Expected: req.Expected,
	})
	status := http.StatusOK
	switch {
	case errors.Is(err, dbviewer.ErrRedisValueChanged):
		status = http.StatusConflict
	case errors.Is(err, dbviewer.ErrNotFound):
		status = http.StatusNotFound
	case err != nil:
		status = queryErrorStatus(err)
	}
	rt.recordWriteAuditPath(r, desired.Name, "/redis/write#"+fingerprint, status)
	rt.logger.Info("api: redis key write", slog.String("database", desired.Name),
		slog.String("fingerprint", fingerprint), slog.Int("status", status))
	switch {
	case status == http.StatusConflict:
		writeCodedError(w, status, "value_changed", err.Error())
	case err != nil:
		rt.writeViewerError(w, "api: redis key write failed", desired.Name, err)
	default:
		writeJSON(w, http.StatusOK, redisWriteResponse{Action: req.Action, Key: req.Key})
	}
}
