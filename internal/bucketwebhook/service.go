// Package bucketwebhook delivers signed object created and deleted events of a storage bucket to registered URLs.
package bucketwebhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/whlog"
	"github.com/glincker/levelrail/kit/backoff"
	"github.com/glincker/levelrail/kit/netguard"
)

// Event types a webhook can subscribe to.
const (
	ObjectCreated = "object.created"
	ObjectDeleted = "object.deleted"
)

// EventTypes lists every type a webhook may filter on.
var EventTypes = []string{ObjectCreated, ObjectDeleted}

// Environment switches that relax the receiver URL rules; both default to off.
const (
	EnvAllowHTTP    = "APP_BUCKET_WEBHOOK_ALLOW_HTTP"
	EnvAllowPrivate = "APP_BUCKET_WEBHOOK_ALLOW_PRIVATE"
)

const (
	secretKey     = "signing_secret"
	maxErrorLen   = 300
	maxDrainBytes = 4096
	dueBatch      = 50
	maxURLLen     = 2000
	maxPrefixLen  = 512
	pollEvery     = 5 * time.Second
	backoffSpan   = 120
)

// Sealer is the envelope-encryption surface signing secrets are stored with; *secrets.Manager satisfies it.
type Sealer interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// Store is the persistence surface; *store.DB satisfies it.
type Store interface {
	CreateBucketWebhook(ctx context.Context, w store.BucketWebhook, limit int) error
	ListBucketWebhooks(ctx context.Context, bucketID string) ([]store.BucketWebhook, error)
	GetBucketWebhook(ctx context.Context, id string) (store.BucketWebhook, error)
	SetBucketWebhookSecret(ctx context.Context, id, plain string, sealed bool) error
	DeleteBucketWebhook(ctx context.Context, id string) error
	AddBucketWebhookDelivery(ctx context.Context, d store.BucketWebhookDelivery) (bool, error)
	DueBucketWebhookDeliveries(ctx context.Context, now time.Time, limit int) ([]store.BucketWebhookDelivery, error)
	ListBucketWebhookDeliveries(ctx context.Context, webhookID string, limit int) ([]store.BucketWebhookDelivery, error)
	RecordBucketWebhookAttempt(ctx context.Context, d store.BucketWebhookDelivery, keep int) error
	RequeueBucketWebhookDelivery(ctx context.Context, id string) error
}

// Limits are the live delivery tunables, read on every pass so a settings change applies at once.
type Limits struct {
	MaxAttempts int
	Timeout     time.Duration
	RetryBase   time.Duration
	PerBucket   int
	LogKeep     int
}

// ValidationError is a user-facing problem with a webhook's input.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// ErrSealerUnavailable means a sealed secret cannot be opened because no master key is configured.
var ErrSealerUnavailable = errors.New("bucketwebhook: sealed signing secret needs a master key")

// Event is what callers hand to Emit. Key is relative to the bucket, as users see it.
type Event struct {
	Type       string
	BucketID   string
	BucketName string
	Key        string
	Size       int64
}

type envelope struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Bucket    bucketRef `json:"bucket"`
	Object    objectRef `json:"object"`
}

type bucketRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type objectRef struct {
	Key  string `json:"key"`
	Size int64  `json:"size,omitempty"`
}

// Service manages webhooks and delivers events.
type Service struct {
	st       Store
	sealer   func() Sealer
	limits   func(context.Context) Limits
	client   *http.Client
	logger   *slog.Logger
	now      func() time.Time
	attempts *whlog.Sink
}

// New builds a Service. sealer may return nil, in which case secrets are stored in the clear column.
func New(st Store, sealer func() Sealer, limits func(context.Context) Limits, logger *slog.Logger) *Service {
	// ref: d55e7afce859
	if logger == nil {
		logger = slog.Default()
	}
	client := netguard.NewClientAllowing(EnvAllowPrivate)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Service{st: st, sealer: sealer, limits: limits, client: client, logger: logger, now: time.Now}
}

// Sign returns the X-Signature value for a timestamp and body; receivers verify it the same way as status page webhooks.
func Sign(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte("."))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func envOn(name string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(name)))
	return err == nil && v
}

// ValidateURL applies the scheme and SSRF rules for receiver URLs.
func (s *Service) ValidateURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || len(raw) > maxURLLen {
		return ValidationError("url must be an absolute http or https URL without credentials")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !envOn(EnvAllowHTTP)) {
		return ValidationError("url must use https (set " + EnvAllowHTTP + "=true to allow http)")
	}
	if envOn(EnvAllowPrivate) {
		return nil
	}
	if err := netguard.ValidateURL(ctx, raw); err != nil {
		return ValidationError("url must point to a public host (set " + EnvAllowPrivate + "=true to allow internal targets)")
	}
	return nil
}

func normalizeEvents(in []string) ([]string, error) {
	var out []string
	for _, e := range in {
		e = strings.TrimSpace(e)
		if e == "" || slices.Contains(out, e) {
			continue
		}
		if !slices.Contains(EventTypes, e) {
			return nil, ValidationError("unknown event " + strconv.Quote(e) + ", use " + strings.Join(EventTypes, ", "))
		}
		out = append(out, e)
	}
	return out, nil
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("bucketwebhook: read random: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func serviceName(id string) string { return "bucket-webhook/" + id }

func (s *Service) storeSecret(ctx context.Context, id, secret string) error {
	if sl := s.sealer(); sl != nil {
		if err := sl.SetValue(ctx, serviceName(id), secretKey, secret); err != nil {
			return fmt.Errorf("bucketwebhook: seal secret: %w", err)
		}
		return s.st.SetBucketWebhookSecret(ctx, id, "", true)
	}
	return s.st.SetBucketWebhookSecret(ctx, id, secret, false)
}

func (s *Service) secretFor(ctx context.Context, w store.BucketWebhook) (string, error) {
	if !w.Sealed {
		return w.SecretPlain, nil
	}
	sl := s.sealer()
	if sl == nil {
		return "", ErrSealerUnavailable
	}
	return sl.Resolve(ctx, serviceName(w.ID), secretKey)
}

// Create validates and stores a webhook and returns it with its one-time signing secret.
func (s *Service) Create(ctx context.Context, bucketID, rawURL string, events []string, keyPrefix string) (store.BucketWebhook, string, error) {
	rawURL, keyPrefix = strings.TrimSpace(rawURL), strings.TrimSpace(keyPrefix)
	if err := s.ValidateURL(ctx, rawURL); err != nil {
		return store.BucketWebhook{}, "", err
	}
	if len(keyPrefix) > maxPrefixLen {
		return store.BucketWebhook{}, "", ValidationError("prefix is too long")
	}
	evs, err := normalizeEvents(events)
	if err != nil {
		return store.BucketWebhook{}, "", err
	}
	idPart, err := randHex(8)
	if err != nil {
		return store.BucketWebhook{}, "", err
	}
	secPart, err := randHex(32)
	if err != nil {
		return store.BucketWebhook{}, "", err
	}
	w := store.BucketWebhook{ID: "bwh_" + idPart, BucketID: bucketID, URL: rawURL, Events: evs, KeyPrefix: keyPrefix}
	if err := s.st.CreateBucketWebhook(ctx, w, s.limits(ctx).PerBucket); err != nil {
		return store.BucketWebhook{}, "", err
	}
	secret := "whsec_" + secPart
	if err := s.storeSecret(ctx, w.ID, secret); err != nil {
		_ = s.st.DeleteBucketWebhook(ctx, w.ID)
		return store.BucketWebhook{}, "", err
	}
	got, err := s.st.GetBucketWebhook(ctx, w.ID)
	return got, secret, err
}

// List returns a bucket's webhooks.
func (s *Service) List(ctx context.Context, bucketID string) ([]store.BucketWebhook, error) {
	return s.st.ListBucketWebhooks(ctx, bucketID)
}

// Get returns one webhook of the bucket; a webhook of another bucket reads as not found.
func (s *Service) Get(ctx context.Context, bucketID, id string) (store.BucketWebhook, error) {
	w, err := s.st.GetBucketWebhook(ctx, id)
	if err != nil {
		return store.BucketWebhook{}, err
	}
	if w.BucketID != bucketID {
		return store.BucketWebhook{}, store.ErrBucketWebhookNotFound
	}
	return w, nil
}

// Delete removes a webhook, its log and its sealed secret.
func (s *Service) Delete(ctx context.Context, bucketID, id string) error {
	if _, err := s.Get(ctx, bucketID, id); err != nil {
		return err
	}
	if sl := s.sealer(); sl != nil {
		if err := sl.DeleteAll(ctx, serviceName(id)); err != nil {
			s.logger.Warn("bucketwebhook: delete sealed secret failed", slog.String("webhook", id), slog.String("error", err.Error()))
		}
	}
	return s.st.DeleteBucketWebhook(ctx, id)
}

// Deliveries returns a webhook's log, newest first.
func (s *Service) Deliveries(ctx context.Context, bucketID, id string) ([]store.BucketWebhookDelivery, error) {
	if _, err := s.Get(ctx, bucketID, id); err != nil {
		return nil, err
	}
	return s.st.ListBucketWebhookDeliveries(ctx, id, s.limits(ctx).LogKeep)
}

func matches(w store.BucketWebhook, ev Event) bool {
	if len(w.Events) > 0 && !slices.Contains(w.Events, ev.Type) {
		return false
	}
	return strings.HasPrefix(ev.Key, w.KeyPrefix)
}

// Emit queues ev for every webhook of the bucket whose filters admit it.
func (s *Service) Emit(ctx context.Context, ev Event) error {
	subs, err := s.st.ListBucketWebhooks(ctx, ev.BucketID)
	if err != nil || len(subs) == 0 {
		return err
	}
	now := s.now().UTC()
	sum := sha256.Sum256([]byte(ev.Type + "|" + ev.BucketID + "|" + ev.Key + "|" + strconv.FormatInt(now.UnixNano(), 10)))
	env := envelope{ID: "evt_" + hex.EncodeToString(sum[:12]), Type: ev.Type, CreatedAt: now,
		Bucket: bucketRef{ID: ev.BucketID, Name: ev.BucketName}, Object: objectRef{Key: ev.Key, Size: ev.Size}}
	body, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("bucketwebhook: encode event: %w", err)
	}
	for _, w := range subs {
		if !matches(w, ev) {
			continue
		}
		did, err := randHex(8)
		if err != nil {
			return err
		}
		if _, err := s.st.AddBucketWebhookDelivery(ctx, store.BucketWebhookDelivery{ID: "bwd_" + did, WebhookID: w.ID, EventID: env.ID,
			EventType: ev.Type, Payload: string(body), State: store.WebhookPending, NextAttemptAt: now, CreatedAt: now}); err != nil {
			return err
		}
	}
	return nil
}

func trimErr(err error) string {
	msg := err.Error()
	// The receiver address often carries a token and readers see this text.
	var ue *url.Error
	if errors.As(err, &ue) {
		msg = ue.Op + ": " + ue.Err.Error()
	}
	if len(msg) > maxErrorLen {
		msg = msg[:maxErrorLen]
	}
	return msg
}

// send posts one signed body and returns the HTTP status (0 when no response arrived).
func (s *Service) send(ctx context.Context, w store.BucketWebhook, d store.BucketWebhookDelivery) (int, error) {
	secret, err := s.secretFor(ctx, w)
	if err != nil {
		return 0, err
	}
	if err := s.ValidateURL(ctx, w.URL); err != nil {
		return 0, err
	}
	rctx, cancel := context.WithTimeout(ctx, s.limits(ctx).Timeout)
	defer cancel()
	body := []byte(d.Payload)
	ts := strconv.FormatInt(s.now().Unix(), 10)
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("bucketwebhook: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", Sign(secret, ts, body))
	req.Header.Set("X-Event-Id", d.EventID)
	req.Header.Set("X-Event-Type", d.EventType)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	// Read only so the connection can be reused; the body is never stored.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("receiver answered HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// ProcessDue attempts every delivery whose time has come and returns how many it tried.
func (s *Service) ProcessDue(ctx context.Context) (int, error) {
	due, err := s.st.DueBucketWebhookDeliveries(ctx, s.now().UTC(), dueBatch)
	if err != nil {
		return 0, err
	}
	for _, d := range due {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		s.attempt(ctx, d)
	}
	return len(due), nil
}

func (s *Service) attempt(ctx context.Context, d store.BucketWebhookDelivery) {
	now := s.now().UTC()
	lim := s.limits(ctx)
	w, err := s.st.GetBucketWebhook(ctx, d.WebhookID)
	if err != nil {
		d.State, d.LastError = store.WebhookFailed, "webhook removed"
	} else {
		began := time.Now()
		code, sendErr := s.send(ctx, w, d)
		d.Attempts++
		s.logAttempt(ctx, d, code, sendErr, time.Since(began))
		d.LastStatus = code
		switch {
		case sendErr == nil:
			d.State, d.LastError, d.DeliveredAt = store.WebhookDelivered, "", &now
		case d.Attempts >= lim.MaxAttempts:
			d.State, d.LastError = store.WebhookFailed, trimErr(sendErr)
		default:
			d.State, d.LastError = store.WebhookPending, trimErr(sendErr)
			d.NextAttemptAt = now.Add(backoff.Exponential(lim.RetryBase, lim.RetryBase*backoffSpan, d.Attempts))
		}
	}
	if err := s.st.RecordBucketWebhookAttempt(ctx, d, lim.LogKeep); err != nil {
		s.logger.Warn("bucketwebhook: record attempt failed", slog.String("error", err.Error()))
	}
}

// Run schedules delivery passes on a timer and returns at once; they stop when ctx ends.
func (s *Service) Run(ctx context.Context) error {
	footprint.After(ctx, pollEvery, pollEvery, func(ctx context.Context) {
		if _, err := s.ProcessDue(ctx); err != nil && ctx.Err() == nil {
			s.logger.Warn("bucketwebhook: delivery pass failed", slog.String("error", err.Error()))
		}
	})
	return nil
}

// SetAttemptSink turns on per-attempt logging; call it before Run.
func (s *Service) SetAttemptSink(sink *whlog.Sink) { s.attempts = sink }

// Redeliver re-queues a retained delivery with a fresh attempt budget; the next pass re-signs the stored payload.
func (s *Service) Redeliver(ctx context.Context, deliveryID string) error {
	return s.st.RequeueBucketWebhookDelivery(ctx, deliveryID)
}

func (s *Service) logAttempt(ctx context.Context, d store.BucketWebhookDelivery, code int, sendErr error, took time.Duration) {
	sum, size := whlog.Digest([]byte(d.Payload))
	err := s.attempts.Record(ctx, whlog.Attempt{Kind: whlog.KindBucket, TargetID: d.WebhookID, DeliveryID: d.ID, Event: d.EventType,
		Attempt: d.Attempts, StatusCode: code, DurationMS: took.Milliseconds(), Error: whlog.ErrText(sendErr), PayloadSHA256: sum, PayloadBytes: size})
	if err != nil {
		s.logger.Warn("bucketwebhook: log attempt failed", slog.String("error", err.Error()))
	}
}

// ResendFailed queues every retained failed delivery of a webhook again, under the same event ids.
func (s *Service) ResendFailed(ctx context.Context, bucketID, id string) (int, error) {
	list, err := s.Deliveries(ctx, bucketID, id)
	if err != nil {
		return 0, err
	}
	n := 0
	// The log is newest first; queue oldest first.
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].State != store.WebhookFailed {
			continue
		}
		if err := s.st.RequeueBucketWebhookDelivery(ctx, list[i].ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
