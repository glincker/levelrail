package cpbackup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
)

// StandbyPrefix keeps standby objects apart from scheduled backups and the replica.
const StandbyPrefix = "cp-standby"

// standbyWake is how often settings are re-read, so a change applies without a restart.
const standbyWake = 10 * time.Second

// StandbyWakeInterval is how often a caller deferring Run should look for a target.
const StandbyWakeInterval = standbyWake

// Standby states. Anything but StandbyFresh means the copy cannot be trusted to be current.
const (
	StandbyOff           = "off"
	StandbyNotConfigured = "not_configured"
	StandbyPending       = "pending"
	StandbyFresh         = "fresh"
	StandbyStale         = "stale"
	StandbyFailed        = "failed"
)

// StandbyConfig is the live configuration. An empty TargetID means off.
type StandbyConfig struct {
	TargetID   string
	Interval   time.Duration
	StaleAfter time.Duration
}

// StandbyStatus is the status row of the standby copy. It never carries credentials.
type StandbyStatus struct {
	State             string `json:"state"`
	TargetID          string `json:"target_id"`
	IntervalSeconds   int    `json:"interval_seconds"`
	StaleAfterSeconds int    `json:"stale_after_seconds"`
	// LastSyncAt is the last time the destination was confirmed to hold the current database.
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastShipAt *time.Time `json:"last_ship_at,omitempty"`
	SizeBytes  int64      `json:"size_bytes,omitempty"`
	ObjectKey  string     `json:"object_key,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// Standby keeps a fresh encrypted snapshot of the control plane database at a second location.
// It is a Replicator with its own destination, two overwritten slots and a freshness verdict.
type Standby struct {
	Svc    *Service
	DBPath string
	Config func(context.Context) StandbyConfig
	// Allowed vetoes destinations the standby copy must never use; nil allows all.
	Allowed func(ctx context.Context, targetID string) error

	mu       sync.Mutex
	rep      *Replicator
	identity string
	lastTry  time.Time
	lastSync time.Time
	// slotsLeft counts uploads still owed so no slot keeps a copy of an older identity.
	slotsLeft int
	failure   string
	missing   bool
}

// Run syncs on the configured interval until ctx ends.
func (b *Standby) Run(ctx context.Context) {
	// ref: 39b459453b90
	footprint.After(ctx, standbyWake, standbyWake, func(ctx context.Context) {
		if !b.due(ctx) {
			return
		}
		if err := b.Sync(ctx); err != nil && !errors.Is(err, context.Canceled) {
			b.Svc.logger().Warn("control plane standby copy failed", slog.String("error", err.Error()))
		}
	})
}

func (b *Standby) due(ctx context.Context) bool {
	cfg := b.Config(ctx)
	identity, idErr := b.identityFor(ctx, cfg.TargetID)
	b.mu.Lock()
	defer b.mu.Unlock()
	if cfg.TargetID == "" {
		b.rep, b.identity, b.failure, b.missing = nil, "", "", false
		b.lastSync, b.lastTry = time.Time{}, time.Time{}
		return false
	}
	changed := idErr == nil && b.identity != "" && b.identity != identity
	return changed || b.lastTry.IsZero() || b.Svc.now().Sub(b.lastTry) >= cfg.Interval
}

// identityFor names what a copy depends on: the destination and the keys that can open it.
func (b *Standby) identityFor(ctx context.Context, targetID string) (string, error) {
	if targetID == "" {
		return "", nil
	}
	settings, err := b.Svc.Store.GetCPDRSettings(ctx)
	if err != nil {
		return "", fmt.Errorf("load settings: %w", err)
	}
	return targetID + "|" + strings.Join(b.Svc.recipients(settings), ","), nil
}

func (b *Standby) allowed(ctx context.Context, targetID string) error {
	if b.Allowed == nil {
		return nil
	}
	return b.Allowed(ctx, targetID)
}

// Check reports why a destination cannot be used, before it is saved.
func (b *Standby) Check(ctx context.Context, targetID string) error {
	cfg, err := b.Svc.Store.GetCPDRSettings(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	if len(cfg.Recipients) == 0 {
		return fmt.Errorf("%w: add an age recipient in the disaster recovery settings first", ErrInvalid)
	}
	err = b.allowed(ctx, targetID)
	if err == nil {
		_, _, err = b.Svc.Dest.Open(ctx, targetID)
	}
	if err != nil {
		b.Svc.logger().Warn("standby destination rejected", slog.String("error", err.Error()))
		return fmt.Errorf("%w: that backup target cannot be opened", ErrInvalid)
	}
	return nil
}

// Sync brings the destination up to date once and records the verdict.
func (b *Standby) Sync(ctx context.Context) error {
	cfg := b.Config(ctx)
	if cfg.TargetID == "" {
		return nil
	}
	identity, err := b.identityFor(ctx, cfg.TargetID)
	if err != nil {
		return b.record(nil, err)
	}
	b.mu.Lock()
	if b.rep == nil || b.identity != identity {
		// A new destination or key set starts over: nothing shipped so far counts for it.
		b.rep = &Replicator{Svc: b.Svc, DBPath: b.DBPath, Interval: cfg.Interval, TargetID: cfg.TargetID, Prefix: StandbyPrefix}
		b.identity, b.lastSync, b.lastTry, b.failure, b.missing = identity, time.Time{}, time.Time{}, "", false
		b.slotsLeft = len(replicaSlots)
	}
	rep := b.rep
	b.mu.Unlock()

	if err := b.allowed(ctx, cfg.TargetID); err != nil {
		b.markTried()
		return b.record(rep, fmt.Errorf("open destination: %w", err))
	}
	shipped, busy, err := b.ship(ctx, rep)
	if busy {
		return nil // another backup holds the lock; the next wake retries.
	}
	b.markTried()
	if err != nil {
		return b.record(rep, err)
	}
	if !shipped {
		if err := b.confirm(ctx, rep, cfg.TargetID); err != nil {
			b.mu.Lock()
			b.rep = nil // ship again from scratch.
			b.mu.Unlock()
			return b.record(nil, err)
		}
	}
	return b.record(rep, nil)
}

func (b *Standby) markTried() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lastTry = b.Svc.now()
}

// ship ticks the replicator, repeating after a new identity until every slot is rewritten.
func (b *Standby) ship(ctx context.Context, rep *Replicator) (shipped, busy bool, err error) {
	for {
		ok, err := rep.Tick(ctx)
		if err != nil {
			return shipped, false, err
		}
		if rep.Status().PendingSince != nil {
			return shipped, true, nil
		}
		if !ok {
			return shipped, false, nil
		}
		shipped = true
		b.mu.Lock()
		b.slotsLeft--
		again := b.slotsLeft > 0
		b.mu.Unlock()
		if !again {
			return true, false, nil
		}
		rep.forceNext()
	}
}

// confirm checks an unchanged copy is still at the destination before calling it current.
func (b *Standby) confirm(ctx context.Context, rep *Replicator, targetID string) error {
	key, size := rep.lastObject()
	if key == "" {
		return errors.New("verify: nothing has been uploaded")
	}
	bucket, _, err := b.Svc.Dest.Open(ctx, targetID)
	if err != nil {
		return fmt.Errorf("open destination: %w", err)
	}
	if err := confirmObject(ctx, bucket, key, size); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	if _, err := readAll(ctx, bucket, ManifestKey(key)); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	return nil
}

func (b *Standby) record(rep *Replicator, err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rep != nil && rep != b.rep {
		return err
	}
	b.missing = errors.Is(err, ErrNotConfigured)
	if err != nil {
		b.failure = standbyReason(err)
		return err
	}
	b.failure, b.lastSync = "", b.Svc.now().UTC()
	return nil
}

// standbyReason is the user-facing cause. Raw errors can name endpoints, so they stay in the log.
func standbyReason(err error) string {
	switch msg := err.Error(); {
	case errors.Is(err, ErrNotConfigured):
		return "no age recipient is configured in the disaster recovery settings"
	case strings.HasPrefix(msg, "open destination"):
		return "the backup target could not be opened"
	case strings.HasPrefix(msg, "verify"):
		return "the copy at the destination is missing or incomplete"
	case strings.HasPrefix(msg, "recipients"), strings.HasPrefix(msg, "load settings"):
		return "the disaster recovery settings could not be read"
	default:
		return "the snapshot could not be taken or uploaded, see the server log"
	}
}

// Status reports the copy against the current settings.
func (b *Standby) Status(ctx context.Context) StandbyStatus {
	cfg := b.Config(ctx)
	// A window shorter than two intervals would call a healthy copy stale.
	staleAfter := max(cfg.StaleAfter, 2*cfg.Interval)
	st := StandbyStatus{State: StandbyOff, TargetID: cfg.TargetID, IntervalSeconds: int(cfg.Interval / time.Second), StaleAfterSeconds: int(staleAfter / time.Second)}
	if cfg.TargetID == "" {
		return st
	}
	identity, idErr := b.identityFor(ctx, cfg.TargetID)
	b.mu.Lock()
	defer b.mu.Unlock()
	st.State = StandbyPending
	if b.identity != "" && idErr == nil && b.identity != identity {
		return st
	}
	if b.rep != nil {
		st.ObjectKey, st.SizeBytes = b.rep.lastObject()
		st.LastShipAt = b.rep.Status().LastShipAt
	}
	if !b.lastSync.IsZero() {
		at := b.lastSync
		st.LastSyncAt = &at
	}
	switch {
	case b.missing:
		st.State, st.Error = StandbyNotConfigured, b.failure
	case b.failure != "":
		st.State, st.Error = StandbyFailed, b.failure
	case st.LastSyncAt == nil:
	case b.Svc.now().Sub(b.lastSync) > staleAfter:
		st.State = StandbyStale
	default:
		st.State = StandbyFresh
	}
	return st
}

// StandbyCopy returns the standby copy, nil when it was not wired.
func (s *Service) StandbyCopy() *Standby { return s.Standby }
