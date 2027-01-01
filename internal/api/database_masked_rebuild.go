package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Empty while only the socket-only init server is up, so a restore never lands on it.
const clusterIDSQL = `SELECT system_identifier FROM pg_control_system() WHERE current_setting('listen_addresses') <> '';`

var maskedRebuildPoll = 2 * time.Second

func (rt *Router) clusterID(ctx context.Context, name string) (string, error) {
	// ref: 939012f5e4ad
	out, err := rt.databaseMasker.SQL(ctx, databaseContainerName(name), clusterIDSQL)
	return strings.TrimSpace(out), err
}

// rebuildMaskedCopy moves the masked data into a new cluster. The masked cluster still holds the originals
// in its write ahead log, so it is destroyed with its volume and never serves a consumer.
func (rt *Router) rebuildMaskedCopy(ctx context.Context, b store.DatabaseBranch, engine string) error {
	refuse := func(why string, err error) error {
		if err != nil {
			rt.logger.Error("api: rebuild masked copy failed", slog.String("branch", b.DatabaseName), slog.String("step", why), slog.String("error", err.Error()))
		}
		return &dbmask.SafeError{Reason: why}
	}
	c, ok := rt.branchCloner.(*routerBranchCloner)
	if !ok || c.dumper == nil || c.restorer == nil || rt.databaseMasker == nil || rt.execRuntime == nil {
		return refuse("moving the masked data to a fresh cluster is not configured on this control plane", nil)
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, b.DatabaseName)
	if err != nil {
		return refuse("could not load the copy", err)
	}
	if d.PITREnabled || d.PubliclyAccessible {
		return refuse("the copy has archiving or public access turned on", nil)
	}
	before, err := rt.clusterID(ctx, b.DatabaseName)
	if err != nil || before == "" {
		return refuse("could not identify the staging cluster", err)
	}
	if err := backup.CheckWorkDirSpace(); err != nil {
		return refuse("not enough free disk to move the masked data", err)
	}
	f, err := os.CreateTemp("", "masked-copy-*.dump")
	if err != nil {
		return refuse("could not create a work file", err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	if err := rt.dumpMasked(ctx, c, f, b.DatabaseName, engine); err != nil {
		return refuse("could not dump the masked data", err)
	}
	if err := rt.cleanupBranchInstance(ctx, b.DatabaseName, d.InstanceID); err != nil {
		return refuse("could not destroy the staging cluster", err)
	}
	if err := rt.rotateBranchPassword(ctx, b.DatabaseName, engine); err != nil {
		return refuse("could not rotate the password", err)
	}
	if err := rt.databases.StartDatabaseUnlessUpgrading(ctx, b.DatabaseName); err != nil {
		return refuse("could not start the fresh cluster", err)
	}
	rt.nudgeReconciler()
	if err := rt.waitFreshCluster(ctx, b.DatabaseName, before); err != nil {
		return refuse("the fresh cluster did not come up", err)
	}
	if bs, ok := rt.databases.(branchAPIStore); ok {
		if cur, err := bs.GetDatabaseBranch(ctx, b.DatabaseName); err != nil || cur.ID != b.ID {
			return refuse("the copy changed while it was being moved", err)
		}
	}
	if now, err := rt.databases.GetDesiredDatabase(ctx, b.DatabaseName); err != nil || now.InstanceID != d.InstanceID {
		return refuse("the copy changed while it was being moved", err)
	}
	if err := c.restorer.Restore(ctx, engine, databaseContainerName(b.DatabaseName), f); err != nil {
		return refuse("could not restore into the fresh cluster", err)
	}
	return nil
}

func (rt *Router) dumpMasked(ctx context.Context, c *routerBranchCloner, f *os.File, name, engine string) error {
	dump, _, err := c.dumper.Dump(ctx, engine, databaseContainerName(name), false)
	if err != nil {
		return err
	}
	defer func() { _ = dump.Close() }()
	var src io.Reader = dump
	limit := int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyBranchesSlowPathMaxBytes))
	if limit > 0 {
		src = io.LimitReader(dump, limit+1)
	}
	n, err := io.Copy(f, src)
	if err != nil {
		return err
	}
	if n == 0 || (limit > 0 && n > limit) {
		return errors.New("api: masked dump is empty or over the size limit")
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

// waitFreshCluster waits for a serving cluster and fails if it is the staging one, meaning its volume survived.
func (rt *Router) waitFreshCluster(ctx context.Context, name, staging string) error {
	t := time.NewTicker(maskedRebuildPoll)
	defer t.Stop()
	for {
		id, err := rt.clusterID(ctx, name)
		if err == nil && id != "" {
			if id != staging {
				return nil
			}
			// The old container can still answer for a moment, so keep waiting until the deadline.
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("api: wait for a fresh cluster of %q: %w", name, ctx.Err())
		case <-t.C:
		}
	}
}
