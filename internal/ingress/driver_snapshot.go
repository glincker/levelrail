package ingress

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/ingresstrust"
)

// SnapshotStatus is what the driver knows about its route snapshot.
type SnapshotStatus struct {
	Enabled bool
	// SavedAt is the last successful write or the age of the restored file.
	SavedAt time.Time
	// Restored is true when this process started serving from the snapshot.
	Restored bool
	// RestoreError is why a present snapshot was not used; empty when it was
	// used or there was none.
	RestoreError string
	// SaveError is the last write failure, cleared by the next success.
	SaveError string
}

// SetSnapshot makes Apply persist every config it loads and enables
// RestoreSnapshot. fingerprint is InheritedSockets.Fingerprint.
func (d *Driver) SetSnapshot(store *SnapshotStore, fingerprint string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.snapshot = store
	d.snapshotFingerprint = fingerprint
}

// SnapshotStatus reports the snapshot state for doctor.
func (d *Driver) SnapshotStatus() SnapshotStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := d.snapStatus
	st.Enabled = d.snapshot != nil
	return st
}

// RestoreSnapshot loads the saved config into Caddy so the listeners serve
// before the first reconcile. A missing, corrupt or stale snapshot is not an
// error for the caller: it returns false and the normal reconcile path runs.
func (d *Driver) RestoreSnapshot(ctx context.Context) (bool, error) {
	d.mu.Lock()
	store, fp, admin := d.snapshot, d.snapshotFingerprint, d.adminListen
	d.mu.Unlock()
	if store == nil {
		return false, nil
	}
	data, err := store.Load(fp)
	if errors.Is(err, ErrNoSnapshot) {
		return false, nil
	}
	if err != nil {
		d.noteRestoreFailure(err)
		return false, err
	}
	data.Config = refreshHopMarker(data.Config)
	if admin != "" {
		if data.Config, err = withAdmin(data.Config, admin); err != nil {
			err = fmt.Errorf("ingress: restore snapshot: admin endpoint: %w", err)
			d.noteRestoreFailure(err)
			return false, err
		}
	}
	// The listeners open during the load, so the rules must be in force first.
	data.Edge.publish()
	if err := loadConfig(data.Config, true); err != nil {
		err = fmt.Errorf("ingress: restore snapshot: load config: %w", err)
		d.noteRestoreFailure(err)
		return false, err
	}
	d.mu.Lock()
	d.lastApplied = append([]byte(nil), data.Config...)
	d.lastGood = d.lastApplied
	d.listenPorts = make(map[int]bool, len(data.Ports))
	for _, p := range data.Ports {
		d.listenPorts[p] = true
	}
	d.snapshotEdge = data.Edge
	d.snapStatus.Restored = true
	d.snapStatus.SavedAt = data.SavedAt
	d.snapStatus.RestoreError = ""
	d.mu.Unlock()
	d.logger.InfoContext(ctx, "ingress serving from route snapshot before the first reconcile",
		"config_bytes", len(data.Config), "saved_at", data.SavedAt)
	return true, nil
}

var hopMarkerRE = regexp.MustCompile(`("` + ingresstrust.HeaderName + `"\s*:\s*\[\s*")[^"]*(")`)

// refreshHopMarker swaps the control plane hop marker saved by a previous
// process for this one's, so restored routes are not refused until the first reconcile.
func refreshHopMarker(cfg []byte) []byte {
	return hopMarkerRE.ReplaceAll(cfg, []byte("${1}"+ingresstrust.Secret()+"${2}"))
}

func (d *Driver) noteRestoreFailure(err error) {
	d.mu.Lock()
	d.snapStatus.RestoreError = err.Error()
	d.mu.Unlock()
}

// refreshSnapshotEdge saves again when only the settings beside the config changed.
func (d *Driver) refreshSnapshotEdge(payload []byte) {
	d.mu.Lock()
	same := d.snapshot == nil || reflect.DeepEqual(d.snapshotEdge, currentEdgeSources())
	d.mu.Unlock()
	if !same {
		d.saveSnapshot(payload)
	}
}

func (d *Driver) saveSnapshot(payload []byte) {
	d.mu.Lock()
	store, fp := d.snapshot, d.snapshotFingerprint
	ports := make([]int, 0, len(d.listenPorts))
	for p := range d.listenPorts {
		ports = append(ports, p)
	}
	d.mu.Unlock()
	if store == nil {
		return
	}
	sort.Ints(ports)
	now := time.Now().UTC()
	edge := currentEdgeSources()
	err := store.Save(SnapshotData{SavedAt: now, Fingerprint: fp, Ports: ports, Config: payload, Edge: edge})
	d.mu.Lock()
	// A failed save is tried again every pass, so only the first one is logged.
	failedBefore := d.snapStatus.SaveError != ""
	if err != nil {
		d.snapStatus.SaveError = err.Error()
	} else {
		d.snapStatus.SaveError = ""
		d.snapStatus.SavedAt = now
		d.snapshotEdge = edge
	}
	d.mu.Unlock()
	if err != nil && !failedBefore {
		d.logger.Warn("ingress route snapshot not saved, a restart will wait for the first reconcile", "error", err)
	}
}

// SnapshotCheck is the result of a dry-run snapshot verification.
type SnapshotCheck struct {
	SavedAt     time.Time
	ConfigBytes int
}

// ErrNoAppliedConfig means nothing has been applied yet, so there is nothing to snapshot.
var ErrNoAppliedConfig = errors.New("ingress: no applied config to snapshot")

// VerifySnapshot opens the snapshot the way a restart would, without loading it into Caddy.
func (d *Driver) VerifySnapshot() (SnapshotCheck, error) {
	d.mu.Lock()
	store, fp := d.snapshot, d.snapshotFingerprint
	d.mu.Unlock()
	if store == nil {
		return SnapshotCheck{}, ErrNoSnapshot
	}
	data, err := store.Load(fp)
	if err != nil {
		return SnapshotCheck{}, err
	}
	return SnapshotCheck{SavedAt: data.SavedAt, ConfigBytes: len(data.Config)}, nil
}

// SaveSnapshotNow writes the currently applied config to the snapshot file.
func (d *Driver) SaveSnapshotNow() error {
	d.mu.Lock()
	payload := append([]byte(nil), d.lastApplied...)
	store := d.snapshot
	d.mu.Unlock()
	if store == nil {
		return ErrNoSnapshot
	}
	if len(payload) == 0 {
		return ErrNoAppliedConfig
	}
	d.saveSnapshot(payload)
	if msg := d.SnapshotStatus().SaveError; msg != "" {
		return errors.New(msg)
	}
	return nil
}
