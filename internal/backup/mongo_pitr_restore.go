package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultMongoPITRTeardownTimeout = 2 * time.Minute
	// mongoPITRClockSlack covers the control plane and mongod disagreeing on when the backup began.
	mongoPITRClockSlack = 5 * time.Second
)

// MongoPITRStore is the store surface MongoPITRRunner needs.
type MongoPITRStore interface {
	backupResolver
	StartPITRRestoreHistory(ctx context.Context, h store.PITRRestoreHistory) error
	NotePITRRestoreHistory(ctx context.Context, id, note string) error
	FinishPITRRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error
	GetConditions(ctx context.Context, controllerName string) ([]reconcile.Condition, error)
	UpdateDatabaseSuspended(ctx context.Context, name string, suspended bool) error
}

// MongoPITRRuntime is the container runtime surface MongoPITRRunner needs.
type MongoPITRRuntime interface {
	Runtime
	cloneVolumes
	InspectByName(ctx context.Context, name string) (*docker.ContainerState, error)
}

// MongoPITRRestore asks for a new database holding the source as it was at Target.
type MongoPITRRestore struct {
	HistoryID string
	Source    store.DesiredDatabase
	NewName   string
	BackupID  string
	Target    time.Time
	// NewContainer, NewDataVolume and NewController identify the new database.
	NewContainer, NewDataVolume, NewController string
}

// MongoPITRRunner restores a backup into a new MongoDB database and replays the
// captured oplog up to a chosen second. The source database is never touched.
type MongoPITRRunner struct {
	Store   MongoPITRStore
	Secrets SecretsResolver
	// Downloader reads both the base backup and the oplog chunks.
	Downloader Downloader
	Lister     Lister
	Restorer   Restorer
	Runtime    MongoPITRRuntime
	Identities []age.Identity
	Nudge      func()
	Now        func() time.Time

	ReadyTimeout, SettleTimeout, TeardownTimeout, PollInterval time.Duration
}

// MongoPITRRefusal is a request the runner will not carry out; its text is safe
// to show the caller, unlike storage or container errors.
type MongoPITRRefusal struct{ msg string }

func (e *MongoPITRRefusal) Error() string { return e.msg }

func refusef(format string, args ...any) error {
	return &MongoPITRRefusal{fmt.Sprintf(format, args...)}
}

type mongoPITRPlan struct {
	dest         Destination
	prefix       string
	chunks       []oplogChunk
	floor, limit uint32
}

func orDuration(v, def time.Duration) time.Duration {
	// ref: 0458aa87fcd1
	if v > 0 {
		return v
	}
	return def
}

func (r *MongoPITRRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *MongoPITRRunner) pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(orDuration(r.PollInterval, defaultCloneRestoreReadyPollInterval)):
		return nil
	}
}

func (r *MongoPITRRunner) nudge() {
	if r.Nudge != nil {
		r.Nudge()
	}
}

// Validate refuses a restore whose target is outside the captured range, would
// cross a gap, or would write over something that already exists.
func (r *MongoPITRRunner) Validate(ctx context.Context, req MongoPITRRestore) error {
	if req.NewName == req.Source.Name {
		return refusef("the new database must differ from the source")
	}
	if _, err := r.plan(ctx, req); err != nil {
		return err
	}
	return r.refuseExisting(ctx, req)
}

func (r *MongoPITRRunner) refuseExisting(ctx context.Context, req MongoPITRRestore) error {
	exists, err := r.Runtime.VolumeExists(ctx, req.NewDataVolume)
	if err != nil {
		return fmt.Errorf("check volume %q: %w", req.NewDataVolume, err)
	}
	if exists {
		return refusef("volume %q already exists: refusing to restore over it", req.NewDataVolume)
	}
	state, err := r.Runtime.InspectByName(ctx, req.NewContainer)
	if err != nil {
		return fmt.Errorf("inspect %q: %w", req.NewContainer, err)
	}
	if state != nil {
		return refusef("container %q already exists: refusing to restore over it", req.NewContainer)
	}
	return nil
}

func (r *MongoPITRRunner) plan(ctx context.Context, req MongoPITRRestore) (mongoPITRPlan, error) {
	var p mongoPITRPlan
	src := req.Source
	if src.OplogTargetID == "" {
		return p, refusef("oplog capture is not enabled for this database")
	}
	enabledAt, err := time.Parse(time.RFC3339, src.OplogEnabledAt)
	if err != nil {
		return p, fmt.Errorf("oplog capture enable time: %w", err)
	}
	bh, err := r.Store.GetBackupHistory(ctx, req.BackupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		return p, refusef("backup %q was not found", req.BackupID)
	}
	if err != nil {
		return p, fmt.Errorf("get backup %q: %w", req.BackupID, err)
	}
	if bh.Status != store.BackupStatusSucceeded || bh.DatabaseName != src.Name ||
		(bh.ResourceKind != "" && bh.ResourceKind != store.BackupResourceKindDatabase) || !src.OwnsBackup(bh.InstanceID, bh.StartedAt) {
		return p, refusef("backup %q is not a succeeded backup of %q", req.BackupID, src.Name)
	}
	started, err := time.Parse(time.RFC3339, bh.StartedAt)
	if err != nil {
		return p, fmt.Errorf("backup %q start time: %w", bh.ID, err)
	}
	finished, err := time.Parse(time.RFC3339, bh.FinishedAt)
	if err != nil {
		return p, fmt.Errorf("backup %q finish time: %w", bh.ID, err)
	}
	if p.dest, err = resolveCopyDestination(ctx, r.Store, r.Secrets, src.OplogTargetID); err != nil {
		return p, err
	}
	p.prefix = OplogPrefix(src.WALKeyRoot(), enabledAt)
	objs, err := r.Lister.List(ctx, p.dest, p.prefix)
	if err != nil {
		return p, fmt.Errorf("list shipped oplog chunks: %w", err)
	}
	chunks := parseOplogChunks(p.prefix, objs)
	if len(chunks) == 0 {
		return p, refusef("no oplog has been captured yet")
	}
	win := oplogWindow(chunks)
	target := req.Target.UTC().Truncate(time.Second)
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	switch {
	case !started.After(win.Start):
		return p, refusef("backup %q started at %s, outside the unbroken captured range that starts at %s: use a newer backup", bh.ID, bh.StartedAt, stamp(win.Start))
	case !target.After(finished):
		return p, refusef("target time must be after backup %q finished at %s", bh.ID, bh.FinishedAt)
	case target.After(win.End):
		return p, refusef("target time %s is after the captured range, which ends at %s", stamp(target), stamp(win.End))
	}
	floor := started.Add(-mongoPITRClockSlack)
	if floor.Before(win.Start) {
		floor = win.Start
	}
	// limit is exclusive, so the whole requested second is replayed.
	p.floor, p.limit = uint32(floor.Unix()), uint32(target.Unix())+1 //nolint:gosec // BSON timestamps are 32 bit
	first := 0
	for k, c := range chunks {
		if k > 0 && (c.gap || c.from != chunks[k-1].to) {
			first = k
		}
	}
	// Chunks before floor stay: they hold the pieces of long transactions.
	for _, c := range chunks[first:] {
		p.chunks = append(p.chunks, c)
		if c.to.t >= p.limit {
			break
		}
	}
	return p, nil
}

// Run records the attempt, fills the new database and, on any failure, stops it
// and removes its data so a partial copy is never left looking usable. The new
// database must already exist, suspended. Expected to run detached.
func (r *MongoPITRRunner) Run(ctx context.Context, req MongoPITRRestore) error {
	ctx, release, lockErr := LockRestore(ctx, req.NewContainer)
	if lockErr != nil {
		return lockErr
	}
	defer release()
	if err := r.Store.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{
		ID:                  req.HistoryID,
		DatabaseName:        req.Source.Name,
		BaseBackupHistoryID: req.BackupID,
		TargetTimestamp:     req.Target.UTC().Format(time.RFC3339),
		StartedAt:           r.now().UTC().Format(time.RFC3339),
		Error:               cloneNote(req.NewName, clonePreparing),
	}); err != nil {
		return fmt.Errorf("backup: start pitr restore history %q: %w", req.HistoryID, err)
	}
	runErr := r.restore(ctx, req)
	status, errMsg := store.BackupStatusSucceeded, ""
	if runErr != nil {
		status, errMsg = store.BackupStatusFailed, runErr.Error()+cloneLeftover(req.NewName)
	}
	if err := r.Store.FinishPITRRestoreHistory(context.WithoutCancel(ctx), req.HistoryID, status, errMsg, r.now().UTC().Format(time.RFC3339)); err != nil {
		return errors.Join(runErr, fmt.Errorf("backup: finish pitr restore history %q: %w", req.HistoryID, err))
	}
	return runErr
}

func (r *MongoPITRRunner) restore(ctx context.Context, req MongoPITRRestore) (retErr error) {
	plan, err := r.plan(ctx, req)
	if err != nil {
		return err
	}
	if err := r.refuseExisting(ctx, req); err != nil {
		return err
	}
	// Recorded before the volume exists, so a control plane restart cleans it up.
	if err := r.Store.NotePITRRestoreHistory(ctx, req.HistoryID, cloneNote(req.NewName, cloneFilling)); err != nil {
		return fmt.Errorf("record the restore attempt: %w", err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, r.discard(context.WithoutCancel(ctx), req))
		}
	}()
	if err := r.Store.UpdateDatabaseSuspended(ctx, req.NewName, false); err != nil {
		return fmt.Errorf("start database %q: %w", req.NewName, err)
	}
	r.nudge()
	if err := r.waitReady(ctx, req); err != nil {
		return err
	}
	if err := r.restoreBase(ctx, req); err != nil {
		return err
	}
	return r.replay(ctx, req, plan)
}

func (r *MongoPITRRunner) discard(ctx context.Context, req MongoPITRRestore) error {
	if err := r.Store.UpdateDatabaseSuspended(ctx, req.NewName, true); err != nil {
		return fmt.Errorf("cleanup: suspend %q: %w", req.NewName, err)
	}
	r.nudge()
	deadline := time.Now().Add(orDuration(r.TeardownTimeout, defaultMongoPITRTeardownTimeout))
	for {
		state, err := r.Runtime.InspectByName(ctx, req.NewContainer)
		if err != nil {
			return fmt.Errorf("cleanup: inspect %q: %w", req.NewContainer, err)
		}
		if state == nil {
			break
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("cleanup: container %q was not torn down", req.NewContainer)
		}
		if err := r.pause(ctx); err != nil {
			return err
		}
	}
	exists, err := r.Runtime.VolumeExists(ctx, req.NewDataVolume)
	if err != nil || !exists {
		return err
	}
	if err := r.Runtime.RemoveVolume(ctx, req.NewDataVolume); err != nil {
		return fmt.Errorf("cleanup: remove volume %q: %w", req.NewDataVolume, err)
	}
	return nil
}

// The image's first start runs a loopback only mongod, so wait for one that
// listens on the container's own address before writing anything.
const mongoListeningScript = `mongosh --quiet "mongodb://$(hostname):27017/?directConnection=true" --eval 'db.adminCommand({ping: 1})' >/dev/null`

func (r *MongoPITRRunner) waitReady(ctx context.Context, req MongoPITRRestore) error {
	timeout := orDuration(r.ReadyTimeout, defaultCloneRestoreReadyTimeout)
	deadline := time.Now().Add(timeout)
	for {
		conditions, err := r.Store.GetConditions(ctx, req.NewController)
		if err != nil {
			return fmt.Errorf("get conditions for %q: %w", req.NewController, err)
		}
		for _, c := range conditions {
			if c.Type != reconcile.ConditionTypeReady || c.Status != reconcile.ConditionTrue {
				continue
			}
			if _, err := execOutput(ctx, r.Runtime, req.NewContainer, []string{"sh", "-c", mongoListeningScript}); err == nil {
				return nil
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("database %q did not become ready within %s", req.NewName, timeout)
		}
		if err := r.pause(ctx); err != nil {
			return err
		}
	}
}

func (r *MongoPITRRunner) restoreBase(ctx context.Context, req MongoPITRRestore) error {
	deadline := time.Now().Add(orDuration(r.SettleTimeout, defaultCloneRestoreSettleTimeout))
	for {
		err := downloadAndRestore(ctx, r.Store, r.Secrets, r.Downloader, r.Restorer, r.Identities, req.NewName, req.BackupID, store.EngineMongoDB, req.NewContainer)
		var restoreErr *restoreStepError
		if err == nil || !errors.As(err, &restoreErr) || !time.Now().Before(deadline) {
			return err
		}
		if perr := r.pause(ctx); perr != nil {
			return errors.Join(err, perr)
		}
	}
}

const mongoReplayAuthJS = `var d = connect("mongodb://127.0.0.1:27017/admin?directConnection=true"); ` +
	`d.auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD); `

// Replaying applyOps needs more than root has, so a role is granted for the replay only.
const mongoReplayGrantJS = mongoReplayAuthJS +
	`d.createRole({role: "levelrail_oplog_replay", privileges: [{resource: {anyResource: true}, actions: ["anyAction"]}], roles: []}); ` +
	`d.grantRolesToUser(process.env.MONGO_INITDB_ROOT_USERNAME, ["levelrail_oplog_replay"]);`

const mongoReplayRevokeJS = mongoReplayAuthJS +
	`d.revokeRolesFromUser(process.env.MONGO_INITDB_ROOT_USERNAME, ["levelrail_oplog_replay"]); ` +
	`d.dropRole("levelrail_oplog_replay");`

const mongoReplayFile = "/tmp/levelrail-oplog-replay.bson"

// The role is dropped on every exit; the password goes through a 0600 file, not argv.
const mongoReplayScript = `set -e
umask 077
F=$(mktemp)
E=$(mktemp -d)
trap 'rm -rf "$F" "$E" "$1"' EXIT
printf "password: '%s'\n" "$(printf '%s' "$MONGO_INITDB_ROOT_PASSWORD" | sed "s/'/''/g")" > "$F"
mongosh --quiet --nodb --eval "$3" >/dev/null
rc=0
mongorestore --config "$F" --host 127.0.0.1 --port 27017 --username "$MONGO_INITDB_ROOT_USERNAME" ` +
	`--authenticationDatabase admin --oplogReplay --oplogFile="$1" --oplogLimit="$2:0" "$E" || rc=$?
mongosh --quiet --nodb --eval "$4" >/dev/null
exit $rc`

func (r *MongoPITRRunner) replay(ctx context.Context, req MongoPITRRestore, p mongoPITRPlan) error {
	pr, pw := io.Pipe()
	type result struct {
		kept int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var res result
		filter := &oplogFilter{floor: p.floor, limit: p.limit}
		for _, c := range p.chunks {
			var n int
			n, res.err = r.copyChunk(ctx, pw, p, filter, c)
			res.kept += n
			if res.err != nil {
				break
			}
		}
		_ = pw.CloseWithError(res.err)
		done <- res
	}()
	rc, err := r.Runtime.ExecWithInput(ctx, req.NewContainer, []string{"sh", "-c", `umask 077; cat > "$1"`, "sh", mongoReplayFile}, pr)
	if err == nil {
		_, err = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
	_ = pr.CloseWithError(errors.New("backup: oplog copy ended"))
	res := <-done
	if res.err != nil {
		return fmt.Errorf("read captured oplog: %w", res.err)
	}
	if err != nil {
		return fmt.Errorf("copy captured oplog into %q: %w", req.NewContainer, err)
	}
	if res.kept == 0 {
		return nil
	}
	cmd := []string{"sh", "-c", mongoReplayScript, "sh", mongoReplayFile, fmt.Sprint(p.limit), mongoReplayGrantJS, mongoReplayRevokeJS}
	if _, err := execOutput(ctx, r.Runtime, req.NewContainer, cmd); err != nil {
		return fmt.Errorf("replay oplog into %q: %w", req.NewName, err)
	}
	return nil
}

// copyChunk verifies the chunk against its stored hash and end position. A
// failure surfaces before anything is replayed.
func (r *MongoPITRRunner) copyChunk(ctx context.Context, w io.Writer, p mongoPITRPlan, f *oplogFilter, c oplogChunk) (int, error) {
	key := p.prefix + c.name()
	want, err := r.chunkHash(ctx, p.dest, key+oplogHashSuffix)
	if err != nil {
		return 0, fmt.Errorf("read hash of oplog chunk %q: %w", c.name(), err)
	}
	body, err := r.Downloader.Download(ctx, p.dest, key)
	if err != nil {
		return 0, fmt.Errorf("download oplog chunk %q: %w", c.name(), err)
	}
	defer func() { _ = body.Close() }()
	h := sha256.New()
	kept, last, err := f.copy(w, io.TeeReader(body, h))
	if err != nil {
		return kept, err
	}
	if hex.EncodeToString(h.Sum(nil)) != want || c.to.after(last) {
		return kept, fmt.Errorf("oplog chunk %q is truncated or altered", c.name())
	}
	return kept, nil
}

func (r *MongoPITRRunner) chunkHash(ctx context.Context, dest Destination, key string) (string, error) {
	body, err := r.Downloader.Download(ctx, dest, key)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }()
	b, err := io.ReadAll(io.LimitReader(body, 2*sha256.Size))
	return string(b), err
}
