package alerting

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/whlog"
)

// NotificationDelivery is one recorded send attempt through a NotificationChannel, real or test.
type NotificationDelivery struct {
	ID        string
	ChannelID string
	Trigger   string
	Success   bool
	Error     string
	CreatedAt string
	// StatusCode and Took are set only by a real send; Took of zero means nothing was sent.
	StatusCode int
	Took       time.Duration
}

const notificationDeliveryIDPrefix = "ndl_"

// triggerAlertHeld marks a routed alert held by quiet hours or the rate limit: nothing was sent, so the channel did not fail.
const triggerAlertHeld = "alert-held"

// NewNotificationDeliveryID mirrors NewNotificationChannelID's exact shape.
func NewNotificationDeliveryID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("alerting: generate notification delivery id: %w", err)
	}
	return notificationDeliveryIDPrefix + hex.EncodeToString(b), nil
}

const retryIDMarker = "_r_"

// NewRetryDeliveryID keeps the first failed delivery's id inside the retry's own, linking them without a column.
func NewRetryDeliveryID(retried string) (string, error) {
	id, err := NewNotificationDeliveryID()
	if err != nil {
		return "", err
	}
	if origin := RetryOrigin(retried); origin != "" {
		retried = origin
	}
	return id + retryIDMarker + strings.TrimPrefix(retried, notificationDeliveryIDPrefix), nil
}

// RetryOrigin is the delivery a retry's id points back to, empty for a first attempt.
func RetryOrigin(id string) string {
	_, origin, ok := strings.Cut(id, retryIDMarker)
	if !ok {
		return ""
	}
	return notificationDeliveryIDPrefix + origin
}

// RecordNotificationDelivery persists one delivery attempt. Insert-only:
// a delivery record is never updated once written.
func (db *DB) RecordNotificationDelivery(ctx context.Context, d NotificationDelivery) error {
	now := time.Now().UTC().Format(deliveryTimeLayout)
	_, err := db.ExecContext(ctx, `
		INSERT INTO notification_deliveries (id, channel_id, trigger_reason, success, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, d.ID, d.ChannelID, d.Trigger, boolToInt(d.Success), RedactDeliveryError(secretmask.Mask(d.Error)), now)
	if err != nil {
		return fmt.Errorf("alerting: record notification delivery %q: %w", d.ID, err)
	}
	db.logChannelAttempt(ctx, d)
	if p := db.onDelivery.Load(); p != nil {
		(*p)(ctx, d.ChannelID)
	}
	return nil
}

// CountDeliveriesByTrigger counts the records, across channels, that carry this trigger.
func (db *DB) CountDeliveriesByTrigger(ctx context.Context, trigger string) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_deliveries WHERE trigger_reason = ?`, trigger).Scan(&n); err != nil {
		return 0, fmt.Errorf("alerting: count notification deliveries: %w", err)
	}
	return n, nil
}

// ChannelFailStreak counts the newest deliveries that failed in a row, looking at most limit records back, and returns the latest error.
func (db *DB) ChannelFailStreak(ctx context.Context, channelID string, limit int) (int, string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT success, error FROM notification_deliveries
		WHERE channel_id = ? AND trigger_reason != ?
		ORDER BY created_at DESC LIMIT ?`, channelID, triggerAlertHeld, limit)
	if err != nil {
		return 0, "", fmt.Errorf("alerting: read fail streak of channel %q: %w", channelID, err)
	}
	defer func() { _ = rows.Close() }()
	streak, lastErr := 0, ""
	for rows.Next() {
		var success int
		var msg string
		if err := rows.Scan(&success, &msg); err != nil {
			return 0, "", fmt.Errorf("alerting: scan fail streak row: %w", err)
		}
		if success != 0 {
			break
		}
		if streak == 0 {
			lastErr = msg
		}
		streak++
	}
	if err := rows.Err(); err != nil {
		return 0, "", fmt.Errorf("alerting: read fail streak of channel %q: %w", channelID, err)
	}
	return streak, lastErr, nil
}

// ChannelFailStreaks is ChannelFailStreak's count for every channel in one query. A channel with no failing run is absent.
func (db *DB) ChannelFailStreaks(ctx context.Context, limit int) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT channel_id, success FROM (
			SELECT channel_id, success, ROW_NUMBER() OVER (PARTITION BY channel_id ORDER BY created_at DESC) AS n
			FROM notification_deliveries WHERE trigger_reason != ?
		) WHERE n <= ? ORDER BY channel_id, n`, triggerAlertHeld, limit)
	if err != nil {
		return nil, fmt.Errorf("alerting: read fail streaks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, ended := map[string]int{}, map[string]bool{}
	for rows.Next() {
		var id string
		var success int
		if err := rows.Scan(&id, &success); err != nil {
			return nil, fmt.Errorf("alerting: scan fail streak row: %w", err)
		}
		if success != 0 {
			ended[id] = true
		}
		if !ended[id] {
			out[id]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: read fail streaks: %w", err)
	}
	return out, nil
}

// ListNotificationDeliveries returns up to limit records for channelID, newest first, paginated by an optional before cutoff.
func (db *DB) ListNotificationDeliveries(ctx context.Context, channelID string, limit int, before *time.Time) ([]NotificationDelivery, error) {
	query := `
		SELECT id, channel_id, trigger_reason, success, error, created_at
		FROM notification_deliveries
		WHERE channel_id = ?
	`
	args := []any{channelID}
	if before != nil {
		query += " AND created_at < ?"
		args = append(args, before.UTC().Format(deliveryTimeLayout))
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("alerting: list notification deliveries for channel %q: %w", channelID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []NotificationDelivery
	for rows.Next() {
		var (
			d          NotificationDelivery
			successInt int
		)
		if err := rows.Scan(&d.ID, &d.ChannelID, &d.Trigger, &successInt, &d.Error, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("alerting: scan notification delivery row: %w", err)
		}
		d.Success = successInt != 0
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate notification delivery rows: %w", err)
	}
	return out, nil
}

// maxDeliveryErrorRunes bounds a stored error so one noisy sender cannot bloat history.
const maxDeliveryErrorRunes = 300

// RedactDeliveryError strips secrets and every URL (webhook addresses carry tokens in path or query) from a send error.
func RedactDeliveryError(msg string) string {
	if msg == "" {
		return ""
	}
	msg = urlInText.ReplaceAllString(secretmask.Mask(msg), "[url]")
	if r := []rune(msg); len(r) > maxDeliveryErrorRunes {
		msg = string(r[:maxDeliveryErrorRunes])
	}
	return msg
}

// DeliveryRecorder is the narrow surface Engine and DeployDispatcher need
// to persist a delivery attempt. *DB satisfies it structurally.
type DeliveryRecorder interface {
	RecordNotificationDelivery(ctx context.Context, d NotificationDelivery) error
}

// recordDelivery never returns an error: a history write must not affect whether the send succeeded.
// An empty channelID is a no-op, for targets and rules with no attached channel.
func recordDelivery(ctx context.Context, recorder DeliveryRecorder, logger *slog.Logger, channelID, trigger string, sendErr error) {
	recordTimedDelivery(ctx, recorder, logger, channelID, trigger, sendErr, 0)
}

// recordTimedDelivery also carries the send duration so the attempt log can mirror it; zero means no send happened.
func recordTimedDelivery(ctx context.Context, recorder DeliveryRecorder, logger *slog.Logger, channelID, trigger string, sendErr error, took time.Duration) {
	if channelID == "" {
		return
	}
	id, err := NewNotificationDeliveryID()
	if err != nil {
		logger.Error("alerting: generate notification delivery id failed", slog.String("error", err.Error()))
		return
	}
	errMsg := ""
	if sendErr != nil {
		errMsg = sendErr.Error()
	}
	d := NotificationDelivery{ID: id, ChannelID: channelID, Trigger: trigger, Success: sendErr == nil, Error: errMsg, Took: took}
	var httpErr *notifyHTTPError
	if errors.As(sendErr, &httpErr) {
		d.StatusCode = httpErr.statusCode
	} else if sendErr == nil {
		d.StatusCode = http.StatusOK
	}
	if err := recorder.RecordNotificationDelivery(ctx, d); err != nil {
		logger.Error("alerting: record notification delivery failed",
			slog.String("channel_id", channelID), slog.String("trigger", trigger), slog.String("error", err.Error()))
	}
}

// logChannelAttempt mirrors a sent HTTP delivery into the shared attempt log. Only the channel id,
// status, duration and an error class are kept, never the target URL, headers or message body.
func (db *DB) logChannelAttempt(ctx context.Context, d NotificationDelivery) {
	sink := db.attempts.Load()
	if sink == nil || d.Took <= 0 {
		return
	}
	if c, err := db.GetNotificationChannel(ctx, d.ChannelID); err != nil || c == nil || !isHTTPChannelKind(c.Kind) {
		return
	}
	sum, size := whlog.Digest(nil)
	// Best effort: the attempt log must never change whether the send counts as delivered.
	_ = sink.Record(ctx, whlog.Attempt{Kind: whlog.KindChannel, TargetID: d.ChannelID, DeliveryID: d.ID, Event: d.Trigger,
		Attempt: 1, StatusCode: d.StatusCode, DurationMS: d.Took.Milliseconds(), Error: channelErrorClass(d),
		PayloadSHA256: sum, PayloadBytes: size})
}

func isHTTPChannelKind(k NotifyKind) bool { return k != NotifyEmail }

// channelErrorClass reduces a delivery error to a short label so no URL or receiver text is stored.
func channelErrorClass(d NotificationDelivery) string {
	switch {
	case d.Success:
		return ""
	case d.StatusCode >= http.StatusInternalServerError:
		return "http_5xx"
	case d.StatusCode >= http.StatusBadRequest:
		return "http_4xx"
	case strings.Contains(d.Error, "deadline exceeded") || strings.Contains(d.Error, "timeout"):
		return "timeout"
	default:
		return "transport"
	}
}

// deliveryTimeLayout has a fixed width, because rows are sorted as text and RFC3339Nano drops trailing zeros.
const deliveryTimeLayout = "2006-01-02T15:04:05.000000000Z"
