package backup

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	_ "modernc.org/sqlite" // restored snapshots are opened to check them
)

// Drill stages, recorded on store.BackupDrill.Stage.
const (
	DrillStageObject   = "object"
	DrillStageDownload = "download"
	DrillStageRestore  = "restore"
	DrillStageContent  = "content"
	DrillStageDone     = "done"
)

// DrillStore is the store surface a drill needs.
type DrillStore interface {
	backupResolver
	StartBackupDrill(ctx context.Context, d store.BackupDrill) error
	FinishBackupDrill(ctx context.Context, d store.BackupDrill) error
}

// VolumeRemover deletes a Docker volume by name.
type VolumeRemover interface {
	RemoveVolume(ctx context.Context, name string) error
}

// DatabaseInfo resolves a database's engine and version for a drill.
type DatabaseInfo func(ctx context.Context, databaseName string) (engine, version string, err error)

// DrillRunner restores a stored backup into a scratch resource, validates it
// and destroys the scratch resource, recording every step.
type DrillRunner struct {
	Store      DrillStore
	Secrets    SecretsResolver
	Downloader Downloader
	Prober     ObjectProber
	Identities []age.Identity

	// Volume drills.
	Restorer VolumeRestorer
	Archiver VolumeArchiver
	Volumes  VolumeCreator
	Remover  VolumeRemover

	// Database drills. Any nil leaves databases at integrity-only checks.
	Runtime    docker.Runtime
	DBRestorer Restorer
	DBInfo     DatabaseInfo
	ImageFor   func(engine, version string) string

	// ScratchMemoryBytes and ScratchNanoCPUs cap scratch containers; zero uses the defaults.
	ScratchMemoryBytes int64
	ScratchNanoCPUs    int64

	// MaxConcurrentFn caps drills running at once; unset or non-positive uses DefaultDrillConcurrency.
	MaxConcurrentFn func() int
	// ReservedScheduledFn is how many slots manual drills cannot take; unset or negative uses 1.
	ReservedScheduledFn func() int
	// TimeoutFn bounds one drill; unset or non-positive uses DefaultDrillTimeout.
	TimeoutFn func() time.Duration
	// PidsLimit caps processes in drill helper containers; zero uses DefaultDrillPidsLimit.
	PidsLimit int64
	// tickHook is extra cleanup the drill scheduler runs each tick.
	tickHook atomic.Pointer[func(context.Context)]

	// Cancels lets a person stop a drill; nil means drills cannot be canceled.
	Cancels *RunCancels

	mu     sync.Mutex
	active map[string]string // backup id -> trigger

	// OnFailure is called once for every failed drill.
	OnFailure func(ctx context.Context, d store.BackupDrill)
	Logger    *slog.Logger
	Now       func() time.Time
}

func (r *DrillRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *DrillRunner) log() *slog.Logger { return cmp.Or(r.Logger, slog.Default()) }

// Drill admission errors.
var (
	ErrDrillBusy     = errors.New("a restore drill for this backup is already running")
	ErrDrillCapacity = errors.New("too many restore drills are running, try again later")
)

// Reserve claims the right to drill backupHistoryID for the scheduler and
// returns the release func. It fails when that backup is already being
// drilled or the concurrency cap is reached.
func (r *DrillRunner) Reserve(backupHistoryID string) (func(), error) {
	return r.reserve(backupHistoryID, store.DrillTriggerScheduled)
}

// ReserveManual is Reserve for a user started drill, which may not use the
// slots kept for the scheduler.
func (r *DrillRunner) ReserveManual(backupHistoryID string) (func(), error) {
	return r.reserve(backupHistoryID, store.DrillTriggerManual)
}

func (r *DrillRunner) reserve(backupHistoryID, trigger string) (func(), error) {
	limit := DefaultDrillConcurrency
	if r.MaxConcurrentFn != nil {
		if n := r.MaxConcurrentFn(); n > 0 {
			limit = n
		}
	}
	reserved := 1
	if r.ReservedScheduledFn != nil {
		if n := r.ReservedScheduledFn(); n >= 0 {
			reserved = n
		}
	}
	manualCap := max(limit-reserved, 1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, busy := r.active[backupHistoryID]; busy {
		return nil, ErrDrillBusy
	}
	if len(r.active) >= limit {
		return nil, ErrDrillCapacity
	}
	if trigger == store.DrillTriggerManual {
		manual := 0
		for _, t := range r.active {
			if t == store.DrillTriggerManual {
				manual++
			}
		}
		if manual >= manualCap {
			return nil, ErrDrillCapacity
		}
	}
	if r.active == nil {
		r.active = map[string]string{}
	}
	r.active[backupHistoryID] = trigger
	return func() {
		r.mu.Lock()
		delete(r.active, backupHistoryID)
		r.mu.Unlock()
	}, nil
}

func (r *DrillRunner) timeout() time.Duration {
	if r.TimeoutFn != nil {
		if t := r.TimeoutFn(); t > 0 {
			return t
		}
	}
	return DefaultDrillTimeout
}

// RunDrill executes one drill of backupHistoryID. The drill row is always
// finished; the returned drill carries the outcome. A failed drill returns a
// non-nil error describing it.
func (r *DrillRunner) RunDrill(ctx context.Context, drillID, backupHistoryID, trigger string) (store.BackupDrill, error) {
	reserve := r.Reserve
	if trigger == store.DrillTriggerManual {
		reserve = r.ReserveManual
	}
	release, err := reserve(backupHistoryID)
	if err != nil {
		return store.BackupDrill{ID: drillID, BackupHistoryID: backupHistoryID, Trigger: trigger}, err
	}
	defer release()
	return r.runReserved(ctx, drillID, backupHistoryID, trigger)
}

// runReserved is RunDrill for a caller that already holds the reservation.
func (r *DrillRunner) runReserved(ctx context.Context, drillID, backupHistoryID, trigger string) (store.BackupDrill, error) {
	started := r.now()
	d := store.BackupDrill{
		ID:              drillID,
		BackupHistoryID: backupHistoryID,
		Trigger:         trigger,
		StartedAt:       started.UTC().Format(time.RFC3339),
	}
	bh, err := r.Store.GetBackupHistory(ctx, backupHistoryID)
	if err != nil {
		return d, fmt.Errorf("get backup %q: %w", backupHistoryID, err)
	}
	d.ResourceKind, d.DatabaseName, d.ServiceName, d.VolumeName, d.TargetID = bh.ResourceKind, bh.DatabaseName, bh.ServiceName, bh.VolumeName, bh.TargetID
	drillCtx, canceler := r.Cancels.begin(ctx, store.RunKindDrill, drillID)
	defer canceler.end()
	if err := r.Store.StartBackupDrill(ctx, d); err != nil {
		return d, fmt.Errorf("start drill: %w", err)
	}

	runCtx, cancel := context.WithTimeout(drillCtx, r.timeout())
	// A restore command keeps running after its context ends, so take its container away to end it.
	stopSweep := context.AfterFunc(runCtx, func() {
		sweepCtx, cancel := docker.DetachedContext(ctx)
		defer cancel()
		r.sweepDrill(sweepCtx, drillID)
	})
	runErr := r.execute(runCtx, &d, bh)
	stopSweep()
	if runErr != nil && runCtx.Err() != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			runErr = fmt.Errorf("drill stopped after %s: %w", r.timeout(), runCtx.Err())
		}
		sweepCtx, cancelSweep := docker.DetachedContext(ctx)
		defer cancelSweep()
		r.sweepDrill(sweepCtx, drillID)
	}
	cancel()
	runErr = canceler.settle(ctx, r.Store, r.now(), runErr)
	ctx = context.WithoutCancel(ctx)

	d.DurationMS = r.now().Sub(started).Milliseconds()
	d.FinishedAt = r.now().UTC().Format(time.RFC3339)
	if runErr != nil {
		d.Status = store.DrillStatusFailed
		d.Error = runErr.Error()
		// A failed restore command's stderr can quote rows of the database.
		if d.Stage == DrillStageRestore {
			d.Error = FailureText(runErr)
		}
	} else {
		d.Status = store.DrillStatusPassed
		d.Stage = DrillStageDone
	}
	if err := r.Store.FinishBackupDrill(ctx, d); err != nil {
		return d, fmt.Errorf("finish drill %q: %w", drillID, err)
	}
	if errors.Is(runErr, ErrRunCanceled) {
		d.Status = store.DrillStatusCanceled
		return d, fmt.Errorf("restore drill %q: %w", drillID, runErr)
	}
	if runErr != nil {
		r.log().Error("backup: restore drill failed", slog.String("drill_id", drillID), slog.String("backup_id", backupHistoryID), slog.String("stage", d.Stage), slog.String("error", d.Error))
		if r.OnFailure != nil {
			r.OnFailure(ctx, d)
		}
		if d.Stage == DrillStageRestore {
			return d, fmt.Errorf("restore drill %q failed at %s: %s", drillID, d.Stage, d.Error)
		}
		return d, fmt.Errorf("restore drill %q failed at %s: %w", drillID, d.Stage, runErr)
	}
	return d, nil
}

// FailureText is err as it may be logged: a command that failed gives only its exit code.
func FailureText(err error) string {
	var exit *docker.ExecExitError
	if errors.As(err, &exit) {
		return fmt.Sprintf("the command exited with code %d", exit.ExitCode)
	}
	return err.Error()
}

func (r *DrillRunner) execute(ctx context.Context, d *store.BackupDrill, bh store.BackupHistory) error {
	if bh.Status != store.BackupStatusSucceeded {
		d.Stage = DrillStageObject
		return fmt.Errorf("backup has status %q: only a succeeded backup can be drilled", bh.Status)
	}
	dest, err := resolveCopyDestination(ctx, r.Store, r.Secrets, bh.TargetID)
	if err != nil {
		d.Stage = DrillStageObject
		return err
	}

	d.Stage = DrillStageObject
	if r.Prober != nil {
		info, err := r.Prober.Head(ctx, dest, bh.ObjectKey)
		if err != nil {
			return fmt.Errorf("check object: %w", err)
		}
		if state, reason := CheckObject(info, bh); state != ObjectOK {
			return errors.New(reason)
		}
	}
	d.ObjectOK = true

	if bh.ResourceKind == store.BackupResourceKindVolume {
		if isSQLiteObject(bh) {
			return r.drillSQLite(ctx, d, dest, bh)
		}
		return r.drillVolume(ctx, d, dest, bh)
	}
	return r.drillDatabase(ctx, d, dest, bh)
}

func isSQLiteObject(bh store.BackupHistory) bool {
	return strings.HasSuffix(strings.TrimSuffix(strings.TrimSuffix(bh.ObjectKey, ".age"), ".zst"), ".db")
}

// hashingStream wraps a download so everything read through it is hashed and
// counted, and Drain finishes reading whatever the decoder left behind.
type hashingStream struct {
	rc   io.ReadCloser
	hash interface {
		io.Writer
		Sum([]byte) []byte
	}
	n int64
}

func (h *hashingStream) Read(p []byte) (int, error) {
	n, err := h.rc.Read(p)
	if n > 0 {
		h.n += int64(n)
		_, _ = h.hash.Write(p[:n])
	}
	return n, err
}

func (h *hashingStream) drain() error {
	_, err := io.Copy(io.Discard, h)
	return err
}

func (r *DrillRunner) openObject(ctx context.Context, dest Destination, bh store.BackupHistory) (*hashingStream, error) {
	rc, err := r.Downloader.Download(ctx, dest, bh.ObjectKey)
	if err != nil {
		return nil, fmt.Errorf("download %q: %w", bh.ObjectKey, err)
	}
	return &hashingStream{rc: rc, hash: sha256.New()}, nil
}

func (h *hashingStream) checksum() string { return hex.EncodeToString(h.hash.Sum(nil)) }

func (r *DrillRunner) checkChecksum(d *store.BackupDrill, hs *hashingStream, bh store.BackupHistory) error {
	if bh.ChecksumSHA256 != "" && hs.checksum() != bh.ChecksumSHA256 {
		return errors.New("checksum of the stored object does not match the one recorded at backup time: the object was corrupted or replaced")
	}
	if bh.SizeBytes != 0 && !IsResticKey(bh.ObjectKey) && hs.n != bh.SizeBytes {
		return fmt.Errorf("stored object is %d bytes but %d were uploaded", hs.n, bh.SizeBytes)
	}
	d.ChecksumOK = true
	return nil
}

func (r *DrillRunner) drillVolume(ctx context.Context, d *store.BackupDrill, dest Destination, bh store.BackupHistory) (err error) {
	if r.Restorer == nil || r.Archiver == nil || r.Volumes == nil || r.Remover == nil {
		return errors.New("volume drills are not configured on this control plane")
	}
	scratch := "drill-" + d.ID
	ctx = withHelperHardening(ctx, r.hardenHelper)

	d.Stage = DrillStageDownload
	hs, err := r.openObject(ctx, dest, bh)
	if err != nil {
		return err
	}
	defer func() { _ = hs.rc.Close() }()

	if err := r.Volumes.EnsureVolume(ctx, scratch); err != nil {
		return fmt.Errorf("create scratch volume: %w", err)
	}
	defer func() {
		rmCtx, cancel := docker.DetachedContext(ctx)
		defer cancel()
		if rerr := r.Remover.RemoveVolume(rmCtx, scratch); rerr != nil {
			r.log().Error("backup: remove drill scratch volume failed", slog.String("volume", scratch), slog.String("error", rerr.Error()))
			if err == nil {
				err = fmt.Errorf("drill passed but scratch volume %q could not be removed: %w", scratch, rerr)
			}
		}
	}()

	plain, err := OpenSealed(hs, bh.Codec, r.Identities)
	if err != nil {
		return err
	}
	defer func() { _ = plain.Close() }()
	archive, wait := manifestTee(plain)

	d.Stage = DrillStageRestore
	rerr := r.Restorer.Restore(ctx, scratch, archive)
	drainErr := hs.drain()
	srcMan, manErr := wait()
	if rerr != nil {
		return fmt.Errorf("restore into scratch volume: %w", rerr)
	}
	if drainErr != nil {
		return fmt.Errorf("read rest of stored object: %w", drainErr)
	}
	d.Stage = DrillStageDownload
	if err := r.checkChecksum(d, hs, bh); err != nil {
		return err
	}
	if manErr != nil {
		return fmt.Errorf("archive is not a readable tar: %w", manErr)
	}
	d.RestoreOK = true

	d.Stage = DrillStageContent
	rc, err := r.Archiver.Archive(ctx, scratch)
	if err != nil {
		return fmt.Errorf("read back scratch volume: %w", err)
	}
	got, gerr := ComputeManifest(rc)
	_ = rc.Close()
	if gerr != nil {
		return fmt.Errorf("read back scratch volume: %w", gerr)
	}
	d.Files, d.Bytes = got.Files, got.Bytes
	if bh.ManifestDigest != "" && srcMan.Digest != bh.ManifestDigest {
		return errors.New("archive content does not match the manifest recorded at backup time")
	}
	if got.Digest != srcMan.Digest {
		return fmt.Errorf("restored volume differs from the archive: archive has %d files and %d bytes, restored volume has %d files and %d bytes", srcMan.Files, srcMan.Bytes, got.Files, got.Bytes)
	}
	d.ContentOK = true
	return nil
}

var sqliteMagic = []byte("SQLite format 3\x00")

func (r *DrillRunner) drillSQLite(ctx context.Context, d *store.BackupDrill, dest Destination, bh store.BackupHistory) error {
	d.Stage = DrillStageDownload
	hs, err := r.openObject(ctx, dest, bh)
	if err != nil {
		return err
	}
	defer func() { _ = hs.rc.Close() }()
	plain, err := OpenSealed(hs, bh.Codec, r.Identities)
	if err != nil {
		return err
	}
	defer func() { _ = plain.Close() }()

	spool, err := os.CreateTemp("", "drill-sqlite-*.db")
	if err != nil {
		return fmt.Errorf("create scratch file: %w", err)
	}
	defer func() { _ = os.Remove(spool.Name()) }()
	defer func() { _ = spool.Close() }()
	if _, err := io.Copy(spool, plain); err != nil {
		return fmt.Errorf("read sqlite snapshot: %w", err)
	}
	if err := hs.drain(); err != nil {
		return err
	}
	if err := r.checkChecksum(d, hs, bh); err != nil {
		return err
	}
	d.Stage = DrillStageContent
	if err := checkSQLiteFile(ctx, spool.Name()); err != nil {
		return err
	}
	d.RestoreOK, d.ContentOK, d.Bytes = true, true, hs.n
	return nil
}

// checkSQLiteFile opens a restored snapshot read only and asks SQLite whether it is intact.
func checkSQLiteFile(ctx context.Context, path string) (err error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return fmt.Errorf("open restored sqlite file: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return fmt.Errorf("sqlite integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("sqlite integrity check: %s", result)
	}
	return nil
}

func (r *DrillRunner) drillDatabase(ctx context.Context, d *store.BackupDrill, dest Destination, bh store.BackupHistory) (err error) {
	d.Stage = DrillStageDownload
	hs, err := r.openObject(ctx, dest, bh)
	if err != nil {
		return err
	}
	defer func() { _ = hs.rc.Close() }()

	var src io.Reader = hs
	size := func() int64 { return hs.n }
	if bh.Codec != "" {
		plain, perr := OpenSealed(hs, bh.Codec, r.Identities)
		if perr != nil {
			return perr
		}
		defer func() { _ = plain.Close() }()
		sr := &sizeReader{r: plain}
		src, size = sr, func() int64 { return sr.n }
	}

	engine, version := "", ""
	if r.DBInfo != nil {
		if e, v, ierr := r.DBInfo(ctx, bh.DatabaseName); ierr == nil {
			engine, version = e, v
		}
	}
	scratchable := r.Runtime != nil && r.DBRestorer != nil && r.ImageFor != nil && scratchSupported(engine)

	header := newHeaderCapture(headerCaptureBytes)
	tail := &tailCapture{maxBytes: tailCaptureBytes}

	if !scratchable {
		all := io.TeeReader(src, io.MultiWriter(header, tail))
		if engine == store.EngineDocumentDB {
			if err := checkDocumentDBArchive(all); err != nil {
				return err
			}
		}
		if _, err := io.Copy(io.Discard, all); err != nil {
			return fmt.Errorf("read stored object: %w", err)
		}
		if err := hs.drain(); err != nil {
			return fmt.Errorf("read rest of stored object: %w", err)
		}
		if err := r.checkChecksum(d, hs, bh); err != nil {
			return err
		}
		d.Stage = DrillStageContent
		if ok, why := validateFormat(engine, header.bytes, tail.bytes(), size()); !ok {
			return errors.New(why)
		}
		d.ContentOK, d.Bytes = true, size()
		return nil
	}

	name := "drill-" + d.ID
	if engine == store.EngineDocumentDB {
		ctx = r.withDrillTool(ctx, name)
	}
	spec := r.scratchSpec(name, engine, version, bh.DatabaseName)
	if err := scratchSearchSpec(engine, &spec); err != nil {
		return err
	}
	if engine == store.EngineDocumentDB {
		if err := documentDBScratchSpec(bh.DatabaseName, &spec); err != nil {
			return err
		}
	}
	r.hardenScratch(&spec)
	if engine == store.EngineDocumentDB {
		raiseDocumentDBScratchMemory(&spec)
	}
	id, err := r.Runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create scratch %s container: %w", engine, err)
	}
	defer func() {
		rmCtx, cancel := docker.DetachedContext(ctx)
		defer cancel()
		if rerr := removeScratch(rmCtx, r.Runtime, id); rerr != nil && err == nil {
			err = fmt.Errorf("drill passed but scratch container %q could not be removed: %w", name, rerr)
		}
	}()
	if err := r.Runtime.Start(ctx, id); err != nil {
		return fmt.Errorf("start scratch %s container: %w", engine, err)
	}

	d.Stage = DrillStageRestore
	if err := r.waitScratchReady(ctx, engine, name); err != nil {
		return fmt.Errorf("scratch %s server not ready: %w", engine, err)
	}
	rerr := r.DBRestorer.Restore(ctx, engine, name, io.TeeReader(src, io.MultiWriter(header, tail)))
	drainErr := hs.drain()
	if rerr != nil {
		return fmt.Errorf("restore into scratch %s container: %w", engine, rerr)
	}
	if drainErr != nil {
		return fmt.Errorf("read rest of stored object: %w", drainErr)
	}
	if err := r.checkChecksum(d, hs, bh); err != nil {
		return err
	}
	d.RestoreOK = true

	d.Stage = DrillStageContent
	if ok, why := validateFormat(engine, header.bytes, tail.bytes(), size()); !ok {
		return errors.New(why)
	}
	if store.IsSearchEngine(engine) {
		objects, err := r.checkSearchContent(ctx, name, engine, bh.ID)
		if err != nil {
			return err
		}
		d.Files, d.Bytes, d.ContentOK = objects, size(), true
		return nil
	}
	if engine == store.EngineDocumentDB {
		collections, verified, err := r.checkDocumentDBContent(ctx, name, bh.ID)
		if err != nil {
			return err
		}
		// Without recorded counts the content is unverified, never reported as ok.
		d.Files, d.Bytes, d.ContentOK = collections, size(), verified
		return nil
	}
	count, err := r.countContent(ctx, name, engine)
	if err != nil {
		return fmt.Errorf("query restored database: %w", err)
	}
	if err := r.runAssertion(ctx, name, engine, bh.DatabaseName); err != nil {
		return err
	}
	d.Files, d.Bytes, d.ContentOK = count, size(), true
	return nil
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}
