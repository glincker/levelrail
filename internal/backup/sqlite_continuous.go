package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// ContinuousStore is the store surface of the short-interval copy loop.
type ContinuousStore interface {
	ListContinuousServiceVolumes(ctx context.Context) ([]store.ServiceVolumeBackupConfig, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	ResolveServiceVolumeDockerName(ctx context.Context, serviceName, volumeName string) (string, error)
	RecordContinuousCopy(ctx context.Context, serviceName, volumeName, at string, size int64) error
	RecordContinuousError(ctx context.Context, serviceName, volumeName, msg string) error
	PruneContinuousVolumeBackups(ctx context.Context, serviceName, volumeName string, keep int) ([]store.PrunedBackup, error)
	DeleteBackupHistory(ctx context.Context, id string) error
	DeleteServiceVolumeBackups(ctx context.Context, serviceName string) error
}

// Bounds the status write and pruning that follow a copy.
const continuousRecordTimeout = time.Minute

// The loop wakes this often; the copy interval itself is a runtime setting.
const continuousWake = 10 * time.Second

// ContinuousWakeInterval is how often a caller deferring Run should look for opted-in volumes.
const ContinuousWakeInterval = continuousWake

// SweepLeftovers removes helpers a previous process left, for callers that defer Run.
func (s *SqliteContinuous) SweepLeftovers(ctx context.Context) { s.sweep(ctx, "local", s.Local) }

// SqliteContinuous copies opted-in SQLite databases to their backup target on a short interval.
type SqliteContinuous struct {
	Store      ContinuousStore
	Runner     *Runner
	Local      docker.Runtime
	Settings   func(ctx context.Context) runtimesettings.BackupContinuous
	Deleter    Deleter
	Tombstones TombstoneStore
	Logger     *slog.Logger

	mu      sync.Mutex
	volumes map[string]*continuousVolume
	swept   map[string]bool
}

type continuousVolume struct {
	copier *SqliteContinuousCopier
	node   string
	target string
	next   time.Time
}

// Run sweeps helpers left by a previous process, then copies until ctx is done.
func (s *SqliteContinuous) Run(ctx context.Context) error {
	// ref: fa94d690f166
	s.sweep(ctx, "local", s.Local)
	defer s.close()
	t := time.NewTicker(continuousWake)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Tick copies every volume that is due and waits for those copies.
func (s *SqliteContinuous) Tick(ctx context.Context) {
	list, err := s.Store.ListContinuousServiceVolumes(ctx)
	if err != nil {
		s.log().Warn("backup: list short-interval copy volumes failed", slog.String("error", err.Error()))
		return
	}
	list = s.dropOrphans(ctx, list)
	cfg := s.Settings(ctx)
	now := s.Runner.now()

	enabled := make(map[string]bool, len(list))
	var due []store.ServiceVolumeBackupConfig
	var states []*continuousVolume
	s.mu.Lock()
	if s.volumes == nil {
		s.volumes = map[string]*continuousVolume{}
	}
	for _, v := range list {
		key := volumeLockKey(v.ServiceName, v.VolumeName)
		enabled[key] = true
		st := s.volumes[key]
		if st == nil {
			st = &continuousVolume{copier: &SqliteContinuousCopier{}}
			s.volumes[key] = st
		}
		// A shorter interval applies now, a longer one after the pending run.
		if now.Before(st.next) && st.next.Sub(now) <= cfg.Interval {
			continue
		}
		due = append(due, v)
		states = append(states, st)
	}
	for key, st := range s.volumes {
		if !enabled[key] {
			st.copier.Close()
			delete(s.volumes, key)
		}
	}
	s.mu.Unlock()

	for _, v := range due {
		// An unreachable node is reported by the copy itself.
		node, rt, err := s.node(ctx, v.ServiceName)
		if err == nil && node != "" {
			s.sweep(ctx, "node:"+node, rt)
		}
	}

	sem := make(chan struct{}, max(cfg.Concurrency, 1))
	var wg sync.WaitGroup
	for i, v := range due {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(v store.ServiceVolumeBackupConfig, st *continuousVolume) {
			defer func() { <-sem; wg.Done() }()
			s.copyOne(ctx, v, st, cfg)
		}(v, states[i])
	}
	wg.Wait()
}

// dropOrphans deletes the schedules of apps that no longer exist, so they stop failing every tick.
func (s *SqliteContinuous) dropOrphans(ctx context.Context, list []store.ServiceVolumeBackupConfig) []store.ServiceVolumeBackupConfig {
	gone := map[string]bool{}
	kept := list[:0:0]
	for _, v := range list {
		if gone[v.ServiceName] {
			continue
		}
		if _, err := s.Store.GetDesiredService(ctx, v.ServiceName); errors.Is(err, store.ErrServiceNotFound) {
			if err := s.Store.DeleteServiceVolumeBackups(ctx, v.ServiceName); err != nil {
				s.log().Warn("backup: remove schedules of a deleted app failed", slog.String("service", v.ServiceName), slog.String("error", err.Error()))
			}
			gone[v.ServiceName] = true
			continue
		}
		kept = append(kept, v)
	}
	return kept
}

func (s *SqliteContinuous) copyOne(ctx context.Context, v store.ServiceVolumeBackupConfig, st *continuousVolume, cfg runtimesettings.BackupContinuous) {
	release, ok := s.Runner.locks().acquire(v.ServiceName, v.VolumeName, true)
	if !ok {
		return // A full backup is running; try again on the next wake.
	}
	st.next = s.Runner.now().Add(cfg.Interval)
	size, copied, err := func() (int64, bool, error) {
		defer release()
		return s.copyAndStore(ctx, v, st, cfg)
	}()
	if ctx.Err() != nil {
		return
	}
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), continuousRecordTimeout)
	defer cancel()
	switch {
	case err != nil:
		s.log().Warn("backup: short-interval copy failed", slog.String("service", v.ServiceName), slog.String("volume", v.VolumeName), slog.String("error", err.Error()))
		err = s.Store.RecordContinuousError(record, v.ServiceName, v.VolumeName, err.Error())
	case !copied:
		err = s.Store.RecordContinuousError(record, v.ServiceName, v.VolumeName, "")
	default:
		err = s.Store.RecordContinuousCopy(record, v.ServiceName, v.VolumeName, s.Runner.now().UTC().Format(time.RFC3339), size)
		s.prune(record, v, cfg.Keep)
	}
	if err != nil {
		s.log().Warn("backup: record short-interval copy status failed", slog.String("service", v.ServiceName), slog.String("volume", v.VolumeName), slog.String("error", err.Error()))
	}
}

// copyAndStore writes the copy to a temp file first, so a failed or partial copy never reaches the target.
func (s *SqliteContinuous) copyAndStore(ctx context.Context, v store.ServiceVolumeBackupConfig, st *continuousVolume, cfg runtimesettings.BackupContinuous) (int64, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	dockerName, err := s.Store.ResolveServiceVolumeDockerName(ctx, v.ServiceName, v.VolumeName)
	if err != nil {
		return 0, false, fmt.Errorf("resolve docker volume name: %w", err)
	}
	node, rt, err := s.node(ctx, v.ServiceName)
	if err != nil {
		return 0, false, err
	}
	if node != "" {
		if err := requireNodeVolume(ctx, rt, v.ServiceName, dockerName); err != nil {
			return 0, false, err
		}
	}
	// A moved app leaves its old node to be swept again in case removal fails.
	if st.node != node {
		s.mu.Lock()
		delete(s.swept, "node:"+st.node)
		s.mu.Unlock()
		st.node = node
	}
	st.copier.Runtime, st.copier.Node = rt, node

	if err := checkDiskSpace(resolveWorkDir(s.Runner.WorkDir)); err != nil {
		return 0, false, err
	}
	tmp, err := os.CreateTemp(resolveWorkDir(s.Runner.WorkDir), "sqlitecopy-*.db")
	if err != nil {
		return 0, false, fmt.Errorf("create temp file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	// A new target holds nothing yet, so an unchanged database must still be written to it.
	if st.target != v.BackupTargetID {
		st.copier.Forget(dockerName, v.SqlitePath)
		st.target = v.BackupTargetID
	}
	res, err := st.copier.Copy(ctx, dockerName, v.SqlitePath, SqliteCopyLimits{MaxBytes: cfg.MaxBytes, Timeout: cfg.Timeout}, tmp)
	if err != nil {
		return 0, false, err
	}
	if res.Skipped {
		return 0, false, nil
	}
	size, err := s.upload(ctx, v, tmp)
	if err != nil {
		st.copier.Forget(dockerName, v.SqlitePath)
		return 0, false, err
	}
	return size, true, nil
}

func (s *SqliteContinuous) upload(ctx context.Context, v store.ServiceVolumeBackupConfig, src io.ReadSeeker) (int64, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return 0, fmt.Errorf("rewind copy: %w", err)
	}
	dest, err := s.Runner.ResolveDestination(ctx, v.BackupTargetID)
	if err != nil {
		return 0, err
	}
	id, err := randomScheduledBackupHistoryID()
	if err != nil {
		return 0, fmt.Errorf("generate history id: %w", err)
	}
	startedAt := s.Runner.now().UTC()
	var sealer *Sealer
	if s.Runner.Volume != nil {
		sealer = s.Runner.Volume.Sealer
	}
	suffix := ""
	if sealer != nil {
		suffix = CodecSuffix(sealer.Codec())
	}
	key := fmt.Sprintf("volumes/%s/%s%s%s-%s.db%s", v.ServiceName, v.VolumeName, store.ContinuousCopyMarker,
		startedAt.Format("20060102T150405Z"), id[len(id)-8:], suffix)

	if err := s.Runner.Store.StartBackupHistory(ctx, store.BackupHistory{
		ID: id, ResourceKind: store.BackupResourceKindVolume, ServiceName: v.ServiceName, VolumeName: v.VolumeName,
		TargetID: v.BackupTargetID, ObjectKey: key, StartedAt: startedAt.Format(time.RFC3339),
	}); err != nil {
		return 0, fmt.Errorf("start history: %w", err)
	}

	var in io.Reader = src
	if sealer != nil {
		sealed := sealer.Seal(src)
		defer func() { _ = sealed.Close() }()
		in = sealed
	}
	counted := &countingReader{r: in, hash: sha256.New()}
	err = s.Runner.Uploader.Upload(ctx, dest, key, counted, -1)
	if err == nil && sealer != nil {
		err = s.Runner.recordSeal(ctx, id, sealedResult{codec: sealer.Codec()})
	}
	status, msg, sum := store.BackupStatusSucceeded, "", hex.EncodeToString(counted.hash.Sum(nil))
	if err != nil {
		status, msg, sum = store.BackupStatusFailed, err.Error(), ""
	}
	record := context.WithoutCancel(ctx)
	if ferr := finishHistoryWithRetry(record, func() error {
		return s.Runner.Store.FinishBackupHistory(record, id, status, counted.n, sum, msg, s.Runner.now().UTC().Format(time.RFC3339))
	}); ferr != nil {
		return 0, errors.Join(err, fmt.Errorf("finish history: %w", ferr))
	}
	if err != nil {
		// The schedule row carries the error; a failed row per interval would flood the history.
		if derr := s.Store.DeleteBackupHistory(record, id); derr != nil {
			s.log().Warn("backup: drop failed short-interval history row", slog.String("id", id), slog.String("error", derr.Error()))
		}
		return 0, fmt.Errorf("upload copy: %w", err)
	}
	return counted.n, nil
}

func (s *SqliteContinuous) prune(ctx context.Context, v store.ServiceVolumeBackupConfig, keep int) {
	pruned, err := s.Store.PruneContinuousVolumeBackups(ctx, v.ServiceName, v.VolumeName, keep)
	if err != nil {
		s.log().Warn("backup: prune short-interval copies failed", slog.String("service", v.ServiceName), slog.String("volume", v.VolumeName), slog.String("error", err.Error()))
		return
	}
	del := &Scheduler{Runner: s.Runner, Deleter: s.Deleter, Tombstones: s.Tombstones, Logger: s.Logger}
	del.deletePrunedObjects(ctx, volumeScheduleKey(v.ServiceName, v.VolumeName), pruned)
}

// node returns where an app's volume lives: "" and the local runtime for this server.
func (s *SqliteContinuous) node(ctx context.Context, serviceName string) (string, docker.Runtime, error) {
	rt, err := s.Runner.Nodes.runtime(ctx, serviceName)
	if err != nil || rt == nil {
		return "", s.Local, err
	}
	svc, err := s.Store.GetDesiredService(ctx, serviceName)
	if err != nil {
		return "", nil, fmt.Errorf("find the node of app %q: %w", serviceName, err)
	}
	return svc.NodeID, rt, nil
}

// sweep removes copy helpers a previous process left on one runtime, once per
// name. Only Run and Tick call it, between copies, so every helper in use is known.
func (s *SqliteContinuous) sweep(ctx context.Context, name string, rt docker.Runtime) {
	if s.swept[name] || rt == nil {
		return
	}
	list, err := rt.ListByPrefix(ctx, sqliteCopyPrefix+"-")
	if err != nil {
		s.log().Warn("backup: sweep copy helpers failed", slog.String("error", err.Error()))
		return
	}
	live := map[string]bool{}
	for _, st := range s.volumes {
		for _, id := range st.copier.helperIDs() {
			live[id] = true
		}
	}
	for _, c := range list {
		// Both marks, never the name alone.
		if live[c.ID] || c.Labels[sqliteCopyLabel] == "" || !strings.HasPrefix(c.Name, sqliteCopyPrefix) {
			continue
		}
		if err := rt.Remove(ctx, c.ID, true); err != nil {
			s.log().Warn("backup: remove orphan copy helper failed", slog.String("container", c.Name), slog.String("error", err.Error()))
			return
		}
	}
	if s.swept == nil {
		s.swept = map[string]bool{}
	}
	s.swept[name] = true
}

func (s *SqliteContinuous) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.volumes {
		st.copier.Close()
	}
}

func (s *SqliteContinuous) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}
