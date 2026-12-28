package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ErrRehearsalCopyUnsupported means a restored copy of this engine cannot be kept running.
var ErrRehearsalCopyUnsupported = errors.New("backup: a restored copy can be kept only for PostgreSQL backups")

// RehearsalCopy says where to keep the restored copy of one backup.
type RehearsalCopy struct {
	// Name is the container name, which is also the host name on Network.
	Name string
	// Network must be an isolated network the caller made; the copy joins no other.
	Network  string
	Password string
	Labels   map[string]string
}

// ReserveRehearsal takes a drill slot for backupID, so a rehearsal counts against the same cap.
func (p *Protection) ReserveRehearsal(backupID string) (func(), error) {
	// ref: 26e39baf1c1f
	if p.Drills == nil {
		return nil, errors.New("restore drills are not configured on this control plane")
	}
	return p.Drills.ReserveManual(backupID)
}

// RestoreRehearsalCopy restores backupID into a capped server on c.Network and leaves it running.
// The caller removes it; on an error it is already gone.
func (p *Protection) RestoreRehearsalCopy(ctx context.Context, backupID string, c RehearsalCopy) error {
	if p.Drills == nil {
		return errors.New("restore drills are not configured on this control plane")
	}
	bh, err := p.Store.GetBackupHistory(ctx, backupID)
	if err != nil {
		return fmt.Errorf("get backup %q: %w", backupID, err)
	}
	return p.Drills.restoreCopy(ctx, bh, c)
}

func (r *DrillRunner) restoreCopy(ctx context.Context, bh store.BackupHistory, c RehearsalCopy) (err error) {
	if c.Name == "" || c.Network == "" || c.Network == drillNetworkNone || c.Password == "" {
		return errors.New("backup: a rehearsal copy needs a name, an isolated network and a password")
	}
	if bh.Status != store.BackupStatusSucceeded {
		return fmt.Errorf("backup has status %q: only a succeeded backup can be restored", bh.Status)
	}
	if r.Runtime == nil || r.DBRestorer == nil || r.ImageFor == nil || r.DBInfo == nil {
		return errors.New("backup: database restores are not configured on this control plane")
	}
	engine, version, err := r.DBInfo(ctx, bh.DatabaseName)
	if err != nil {
		return fmt.Errorf("load database %q: %w", bh.DatabaseName, err)
	}
	if engine != store.EnginePostgres {
		return ErrRehearsalCopyUnsupported
	}
	dest, err := resolveCopyDestination(ctx, r.Store, r.Secrets, bh.TargetID)
	if err != nil {
		return err
	}
	hs, err := r.openObject(ctx, dest, bh)
	if err != nil {
		return err
	}
	defer func() { _ = hs.rc.Close() }()
	var src io.Reader = hs
	if bh.Codec != "" {
		plain, perr := OpenSealed(hs, bh.Codec, r.Identities)
		if perr != nil {
			return perr
		}
		defer func() { _ = plain.Close() }()
		src = plain
	}

	spec := r.scratchSpec(c.Name, engine, version, bh.DatabaseName)
	spec.Env["POSTGRES_PASSWORD"] = c.Password
	r.hardenHelper(&spec)
	spec.NetworkMode, spec.Network = c.Network, &docker.NetworkAttachment{Name: c.Network}
	// The drill orphan sweep must not take this copy while the rehearsal uses it.
	delete(spec.Labels, drillScratchLabel)
	maps.Copy(spec.Labels, c.Labels)

	id, err := r.Runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create restored copy: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeScratch(context.WithoutCancel(ctx), r.Runtime, id))
		}
	}()
	if err := r.Runtime.Start(ctx, id); err != nil {
		return fmt.Errorf("start restored copy: %w", err)
	}
	// Only the main database, which is the one the masking rules cover.
	if err := r.DBRestorer.Restore(withCloneScope(ctx), engine, c.Name, src); err != nil {
		return fmt.Errorf("restore into the copy: %w", err)
	}
	if err := hs.drain(); err != nil {
		return fmt.Errorf("read rest of stored object: %w", err)
	}
	return r.checkChecksum(&store.BackupDrill{}, hs, bh)
}
