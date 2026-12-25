package offlinedrive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"syscall"
	"time"
)

// Settings is the live configuration of the drive copy.
type Settings struct {
	Path           string
	MaxAge         time.Duration
	MinFreeBytes   int64
	UnseenAfter    time.Duration
	NotifyInterval time.Duration
	// DriveIDs are the drives a person approved with init. Others get nothing.
	DriveIDs         []string
	AllowUnencrypted bool
	// RetryBackoff doubles after each failure of one backup, up to RetryBackoffMax.
	RetryBackoff    time.Duration
	RetryBackoffMax time.Duration
	// FailureNotice is how many failures in a row count as lasting.
	FailureNotice int
}

// Item is one finished backup that should be on the drive.
type Item struct {
	Manifest Manifest
	Finished time.Time
}

// Syncer copies missing backups to the drive and reports what happened.
type Syncer struct {
	Settings func(context.Context) Settings
	// Backups lists finished backups, newest first.
	Backups func(context.Context) ([]Item, error)
	// Fetch streams one backup's stored bytes, still sealed when it was sealed.
	Fetch  func(ctx context.Context, historyID string) (io.ReadCloser, error)
	Notify func(context.Context, string) error
	// StateFile remembers when the drive was last seen and when a notice went out.
	StateFile string
	Avoid     []string
	Device    DeviceFunc
	Now       func() time.Time
	Logger    *slog.Logger
}

// Result summarizes one pass.
type Result struct {
	Present bool
	Copied  int
	Already int
	Failed  int
	// Waiting failed before and is not due for another try.
	Waiting     int
	Unencrypted int
	Full        bool
}

type failure struct {
	Count     int       `json:"count"`
	Next      time.Time `json:"next"`
	Permanent bool      `json:"permanent,omitempty"`
	Full      bool      `json:"full,omitempty"`
	Notified  bool      `json:"notified,omitempty"`
}

type state struct {
	Path          string    `json:"path"`
	LastSeen      time.Time `json:"last_seen"`
	LastNotice    time.Time `json:"last_notice"`
	LastReminder  time.Time `json:"last_reminder"`
	PendingCopied int       `json:"pending_copied"`
	FullNotified  bool      `json:"full_notified"`

	DriveID             string             `json:"drive_id"`
	Failures            map[string]failure `json:"failures,omitempty"`
	SameDiskNotified    bool               `json:"same_disk_notified"`
	UnknownNotified     string             `json:"unknown_notified"`
	UnencryptedNotified bool               `json:"unencrypted_notified"`
	PassFailures        int                `json:"pass_failures"`
	PassNotified        bool               `json:"pass_notified"`
}

// ErrUnknownDrive means the drive carries a marker nobody approved.
var ErrUnknownDrive = errors.New("this backup drive was not approved: run backups drive init on it")

// codecSealed is the only stored form that is encrypted.
const codecSealed = "zstd+age"

func (s *Syncer) now() time.Time {
	// ref: d256b0a3e311
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// RunOnce does one pass. An absent drive is not an error.
func (s *Syncer) RunOnce(ctx context.Context) (Result, error) {
	cfg := s.Settings(ctx)
	if cfg.Path == "" {
		return Result{}, nil
	}
	st := s.load()
	now := s.now()
	if st.Path != cfg.Path {
		st = state{Path: cfg.Path, LastSeen: now, LastNotice: st.LastNotice}
	}
	drive, err := Open(cfg.Path, s.Avoid, s.Device)
	if err != nil {
		switch {
		case errors.Is(err, ErrSameDisk):
			if !st.SameDiskNotified {
				st.SameDiskNotified = s.send(ctx, cfg, &st, now, fmt.Sprintf("Nothing is copied to the backup drive at %s: it holds a drive marker but is not a separately mounted drive. Mount the drive there.", cfg.Path))
			}
		case errors.Is(err, ErrNoMarker) || errors.Is(err, fs.ErrNotExist):
			st.SameDiskNotified, st.PassFailures, st.PassNotified, err = false, 0, false, nil
		default:
			s.passFailed(ctx, cfg, &st, now)
		}
		s.remind(ctx, cfg, &st, now)
		return Result{}, errors.Join(err, s.save(st))
	}
	defer func() { _ = drive.Close() }()
	st.SameDiskNotified = false
	id := drive.Marker.ID
	if !slices.Contains(cfg.DriveIDs, id) {
		if st.UnknownNotified != id && s.send(ctx, cfg, &st, now, fmt.Sprintf("A drive that was not approved is mounted at %s, so nothing is copied to it. If it is yours, run: levelrail-cli backups drive init %s", cfg.Path, cfg.Path)) {
			st.UnknownNotified = id
		}
		s.remind(ctx, cfg, &st, now)
		return Result{}, errors.Join(ErrUnknownDrive, s.save(st))
	}
	if st.DriveID != id {
		st.DriveID, st.Failures, st.FullNotified, st.UnencryptedNotified = id, nil, false, false
	}
	st.LastSeen, st.LastReminder = now, time.Time{}
	res, complete, err := s.copyMissing(ctx, drive, cfg, &st, now)
	st.PendingCopied += res.Copied
	switch {
	case complete:
		st.PassFailures, st.PassNotified = 0, false
	case ctx.Err() == nil:
		s.passFailed(ctx, cfg, &st, now)
	}
	s.report(ctx, cfg, &st, res, complete, now)
	return res, errors.Join(err, s.save(st))
}

// copyMissing reports complete when every due backup was looked at.
func (s *Syncer) copyMissing(ctx context.Context, d *Drive, cfg Settings, st *state, now time.Time) (Result, bool, error) {
	res := Result{Present: true}
	d.removePartials(ctx)
	items, err := s.Backups(ctx)
	if err != nil {
		return res, false, fmt.Errorf("list backups: %w", err)
	}
	var errs []error
	failures := map[string]failure{}
	for _, it := range items {
		if ctx.Err() != nil {
			return res, false, ctx.Err()
		}
		if now.Sub(it.Finished) > cfg.MaxAge {
			continue
		}
		id := it.Manifest.HistoryID
		if !cfg.AllowUnencrypted && it.Manifest.Codec != codecSealed {
			res.Unencrypted++
			continue
		}
		name, err := objectName(it.Manifest.ObjectKey)
		if err == nil {
			if m, ok := d.manifest(name); ok {
				if info, serr := d.root.Lstat(name); serr == nil && info.Mode().IsRegular() && info.Size() == m.SizeBytes {
					res.Already++
					continue
				}
			}
		}
		prev := st.Failures[id]
		if prev.Permanent || now.Before(prev.Next) {
			failures[id] = prev
			res.Waiting++
			res.Full = res.Full || prev.Full
			continue
		}
		if free, ok := freeBytes(d.path); ok && free < uint64(max(0, it.Manifest.SizeBytes+cfg.MinFreeBytes)) { //nolint:gosec // clamped above
			res.Full = true
			continue
		}
		// The marker is read again before each copy: a pulled drive stops the pass.
		if !d.stillThere() {
			return res, false, errors.Join(append(errs, errDriveGone)...)
		}
		if err == nil {
			err = s.copyOne(ctx, d, name, it.Manifest)
		}
		switch {
		case err == nil:
			res.Copied++
		case ctx.Err() != nil:
			return res, false, ctx.Err()
		case !d.stillThere():
			return res, false, errors.Join(append(errs, errDriveGone, err)...)
		case errors.Is(err, syscall.ENOSPC):
			// The size looked like it fit, so wait before writing it all again.
			res.Full = true
			prev.Count++
			prev.Full, prev.Next = true, now.Add(backoff(cfg, prev.Count))
			failures[id] = prev
		default:
			res.Failed++
			prev.Count++
			prev.Full, prev.Permanent = false, errors.Is(err, syscall.EFBIG)
			prev.Next = now.Add(backoff(cfg, prev.Count))
			failures[id] = prev
			errs = append(errs, fmt.Errorf("copy backup %s: %w", id, err))
		}
	}
	st.Failures = failures
	return res, true, errors.Join(errs...)
}

var errDriveGone = errors.New("the drive went away during the copy")

func (d *Drive) stillThere() bool {
	m, err := readMarker(d.root)
	return err == nil && m.ID == d.Marker.ID
}

func backoff(cfg Settings, count int) time.Duration {
	wait := cfg.RetryBackoff
	for i := 1; i < count && wait < cfg.RetryBackoffMax; i++ {
		wait *= 2
	}
	return min(wait, cfg.RetryBackoffMax)
}

// copyOne writes to a partial file, reads it back and only then gives it its
// name. A file already under that name is checked and never overwritten.
func (s *Syncer) copyOne(ctx context.Context, d *Drive, name string, m Manifest) (err error) {
	defer func() {
		if err == nil {
			return
		}
		for _, part := range []string{name + partialSuffix, name + manifestSuffix + partialSuffix} {
			if rerr := d.root.Remove(part); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				err = errors.Join(err, rerr)
			}
		}
	}()
	if err := d.root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	want := m.ChecksumSHA256
	info, err := d.root.Lstat(name)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() || info.Size() != m.SizeBytes {
			return fmt.Errorf("%s is already on the drive with other content, left as it is", name)
		}
		got, size, err := d.hash(ctx, name)
		if err != nil {
			return err
		}
		if got != want || size != m.SizeBytes {
			return fmt.Errorf("%s is already on the drive with other content, left as it is", name)
		}
	case errors.Is(err, fs.ErrNotExist):
		body, err := s.Fetch(ctx, m.HistoryID)
		if err != nil {
			return err
		}
		h := sha256.New()
		werr := d.writeFile(name, io.TeeReader(ctxReader{ctx, body}, h))
		if err := errors.Join(werr, body.Close()); err != nil {
			return err
		}
		sum := hex.EncodeToString(h.Sum(nil))
		if want != "" && sum != want {
			return fmt.Errorf("source checksum %s does not match the recorded %s", sum, want)
		}
		got, size, err := d.hash(ctx, name+partialSuffix)
		if err != nil {
			return fmt.Errorf("read back: %w", err)
		}
		if got != sum {
			return fmt.Errorf("read back checksum %s does not match the source %s", got, sum)
		}
		if err := d.root.Rename(name+partialSuffix, name); err != nil {
			return err
		}
		m.ChecksumSHA256, m.SizeBytes = sum, size
	default:
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := d.writeFile(name+manifestSuffix, bytes.NewReader(raw)); err != nil {
		return err
	}
	if err := d.root.Rename(name+manifestSuffix+partialSuffix, name+manifestSuffix); err != nil {
		return err
	}
	return d.syncDir(path.Dir(name))
}

// ctxReader lets a shutdown stop a long copy or hash.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (d *Drive) hash(ctx context.Context, name string) (string, int64, error) {
	f, err := openRegular(d.root, name)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx, f})
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// send delivers one notice unless another went out within the notify interval.
func (s *Syncer) send(ctx context.Context, cfg Settings, st *state, now time.Time, text string) bool {
	if s.Notify == nil || (!st.LastNotice.IsZero() && now.Sub(st.LastNotice) < cfg.NotifyInterval) {
		return false
	}
	st.LastNotice = now
	if err := s.Notify(ctx, text); err != nil {
		if s.Logger != nil {
			s.Logger.Warn("offline drive: notice failed", slog.String("error", err.Error()))
		}
		return false
	}
	return true
}

func (s *Syncer) report(ctx context.Context, cfg Settings, st *state, res Result, complete bool, now time.Time) {
	if !res.Full {
		st.FullNotified = false
	}
	// Once per time the drive fills, not on every pass.
	if res.Full && !st.FullNotified {
		st.FullNotified = s.send(ctx, cfg, st, now, "The backup drive is full, so some new backups have no offline copy. Use a larger or another drive; Levelrail never deletes copies on it.")
	}
	s.reportLasting(ctx, cfg, st, now)
	if !complete || res.Full || res.Failed > 0 {
		return
	}
	left := ""
	if res.Unencrypted > 0 {
		left = fmt.Sprintf(" %d backups were left out because they are not encrypted.", res.Unencrypted)
	}
	if res.Waiting > 0 {
		left += fmt.Sprintf(" %d backups still fail and were not copied.", res.Waiting)
	}
	switch {
	case st.PendingCopied > 0:
		if s.send(ctx, cfg, st, now, fmt.Sprintf("Copied %d backups to the backup drive and read them back.%s Unmount it, then it can be removed. Keep the backup key somewhere else.", st.PendingCopied, left)) {
			st.PendingCopied, st.UnencryptedNotified = 0, res.Unencrypted > 0
		}
	case res.Unencrypted > 0 && !st.UnencryptedNotified:
		st.UnencryptedNotified = s.send(ctx, cfg, st, now, fmt.Sprintf("%d backups are not copied to the backup drive because they are not encrypted. Turn on backup encryption, or allow it with the offline_drive.allow_unencrypted setting.", res.Unencrypted))
	}
}

// passFailed counts passes that could not run to the end and says so once.
func (s *Syncer) passFailed(ctx context.Context, cfg Settings, st *state, now time.Time) {
	st.PassFailures++
	if st.PassFailures >= cfg.FailureNotice && !st.PassNotified {
		st.PassNotified = s.send(ctx, cfg, st, now, fmt.Sprintf("Copying to the backup drive at %s keeps failing, so new backups have no offline copy. The server log has the reason.", cfg.Path))
	}
}

// reportLasting sends one notice covering every backup that keeps failing.
func (s *Syncer) reportLasting(ctx context.Context, cfg Settings, st *state, now time.Time) {
	var ids []string
	for id, f := range st.Failures {
		// A full drive has its own notice.
		if !f.Full && !f.Notified && (f.Permanent || f.Count >= cfg.FailureNotice) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || !s.send(ctx, cfg, st, now, fmt.Sprintf("%d backups keep failing to copy to the backup drive, so they have no offline copy. A file too large for the drive is not tried again (FAT32 stops at 4 GB). The server log has the reason.", len(ids))) {
		return
	}
	for _, id := range ids {
		f := st.Failures[id]
		f.Notified = true
		st.Failures[id] = f
	}
}

func (s *Syncer) remind(ctx context.Context, cfg Settings, st *state, now time.Time) {
	away := now.Sub(st.LastSeen)
	if away < cfg.UnseenAfter || (!st.LastReminder.IsZero() && now.Sub(st.LastReminder) < cfg.UnseenAfter) {
		return
	}
	text := fmt.Sprintf("The backup drive at %s was not seen for %d days, so newer backups have no offline copy. Plug it in and mount it, then check with: levelrail-cli backups drive status", cfg.Path, int(away.Hours()/24))
	if s.send(ctx, cfg, st, now, text) {
		st.LastReminder = now
	}
}

// load treats a missing or damaged state file as a fresh start.
func (s *Syncer) load() state {
	var st state
	if raw, err := os.ReadFile(s.StateFile); err == nil && json.Unmarshal(raw, &st) != nil {
		return state{}
	}
	return st
}

func (s *Syncer) save(st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.StateFile, raw, 0o600); err != nil {
		return fmt.Errorf("save drive state: %w", err)
	}
	return nil
}
