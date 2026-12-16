// Package whlog is the shared contract outbound webhook senders use to log one delivery attempt.
// It imports nothing internal so senders and the store can both depend on it cheaply.
package whlog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Sender kinds, one per outbound webhook family.
const (
	KindEvent  = "event"
	KindBucket = "bucket"
	// KindChannel is a notification channel delivery, keyed by channel id.
	KindChannel = "notification_channel"
)

// MaxErrorLen bounds the stored error text.
const MaxErrorLen = 300

// Attempt is one HTTP attempt to one target. It never carries the payload or any secret,
// only a digest and size; the payload stays in the sender's own retained delivery row.
type Attempt struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	TargetID      string    `json:"target_id"`
	DeliveryID    string    `json:"delivery_id"`
	Event         string    `json:"event"`
	Attempt       int       `json:"attempt"`
	StatusCode    int       `json:"status_code"`
	DurationMS    int64     `json:"duration_ms"`
	Error         string    `json:"error,omitempty"`
	PayloadSHA256 string    `json:"payload_sha256"`
	PayloadBytes  int       `json:"payload_bytes"`
	CreatedAt     time.Time `json:"created_at"`
	// Retain is how many newest rows the store keeps for the target; it is not persisted.
	Retain int `json:"-"`
}

// Recorder persists attempts; *store.DB satisfies it.
type Recorder interface {
	RecordWebhookAttempt(ctx context.Context, a Attempt) error
}

// Sink is a nil-safe recorder plus the live retention lookup.
type Sink struct {
	Recorder Recorder
	Keep     func(ctx context.Context) int
}

// Record stamps the retention and stores the attempt; a nil sink or recorder is a no-op.
func (s *Sink) Record(ctx context.Context, a Attempt) error {
	// ref: 0bb47f08891b
	if s == nil || s.Recorder == nil {
		return nil
	}
	if s.Keep != nil {
		a.Retain = s.Keep(ctx)
	}
	return s.Recorder.RecordWebhookAttempt(ctx, a)
}

// Digest returns the hex SHA-256 and byte size of a payload.
func Digest(payload []byte) (string, int) {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), len(payload)
}

// ErrText shortens an error for storage.
func ErrText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > MaxErrorLen {
		return msg[:MaxErrorLen]
	}
	return msg
}
