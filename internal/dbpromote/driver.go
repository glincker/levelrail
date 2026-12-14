// Package dbpromote carries out the promotion of a Postgres replica that Levelrail runs in a container.
package dbpromote

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ErrNotImplemented is returned for engines without a promotion driver.
var ErrNotImplemented = errors.New("replica promotion is not implemented for this engine yet")

// promoteSQL waits up to 60 seconds for the standby to leave recovery.
const promoteSQL = "SELECT pg_promote(true, 60)"

// Host is the container surface a node offers. An empty id from Find means no such container.
type Host interface {
	Find(ctx context.Context, node, name string) (id string, running bool, err error)
	Exec(ctx context.Context, node, id string, cmd []string, stdin string) (string, error)
	Stop(ctx context.Context, node, id string) error
	// CopyVolume copies a volume into an empty one on the node and refuses a non-empty target.
	CopyVolume(ctx context.Context, node, from, to string) error
}

// Catalog answers what the store knows about a database.
type Catalog interface {
	Engine(ctx context.Context, database string) (string, error)
	// PrimaryNode is the node of the current writer, empty when unknown.
	PrimaryNode(ctx context.Context, database string) (string, error)
	// FenceWriter moves the epoch so no node is the writer, and returns the new epoch.
	FenceWriter(ctx context.Context, database string, expected uint64) (uint64, error)
	// PromoteCopy records the replica on node as the writer at epoch.
	PromoteCopy(ctx context.Context, database, node string, epoch uint64) error
}

// Driver promotes a Postgres replica and leaves the old writer stopped, never deleted.
type Driver struct {
	Host    Host
	Catalog Catalog
	// ReplicaName and PrimaryName give the container names of a copy and of the writer.
	ReplicaName func(database, zone string) string
	PrimaryName func(database string) string
	// ReplicaVolume and DataVolume name the promoted copy's data and the managed database's data.
	ReplicaVolume func(database, zone string) string
	DataVolume    func(database string) string
	// MaxLagSeconds is read live; a replica further behind is refused.
	MaxLagSeconds func(ctx context.Context) int
}

var psql = []string{"sh", "-c", `exec psql -X -q -tA --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

// query returns the last non empty line, so a notice on the same stream cannot break a "t" check.
func (d *Driver) query(ctx context.Context, node, id, sql string) (string, error) {
	// ref: b5e70638931b
	out, err := d.Host.Exec(ctx, node, id, psql, sql+"\n")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), err
}

const lagSQL = `SELECT CASE WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0
ELSE COALESCE(EXTRACT(EPOCH FROM now() - pg_last_xact_replay_timestamp())::bigint, -1) END`

const noWriterNote = "the database is fenced with no writer and nothing was restarted; request a new promotion to retry"

// PromoteReplica runs preflight, fence, promote, verify and the store swap. Each failure names its step.
func (d *Driver) PromoteReplica(ctx context.Context, p store.DatabasePromotion) error {
	engine, err := d.Catalog.Engine(ctx, p.Database)
	if err != nil {
		return fmt.Errorf("read engine: %w", err)
	}
	if engine != store.EnginePostgres {
		return ErrNotImplemented
	}
	id, running, err := d.Host.Find(ctx, p.NodeID, d.ReplicaName(p.Database, p.Zone))
	if err != nil {
		return fmt.Errorf("preflight: find replica container: %w", err)
	}
	if id == "" || !running {
		return errors.New("preflight: the replica container is not running")
	}
	rec, err := d.query(ctx, p.NodeID, id, "SELECT pg_is_in_recovery()")
	if err != nil {
		return fmt.Errorf("preflight: read recovery state: %w", err)
	}
	if rec != "t" {
		return errors.New("preflight: the replica is not in recovery, nothing to promote")
	}
	if err := d.checkLag(ctx, p, id); err != nil {
		return err
	}

	epoch, err := d.Catalog.FenceWriter(ctx, p.Database, p.FenceEpoch)
	if err != nil {
		return fmt.Errorf("fence: move the epoch: %w, nothing was changed", err)
	}
	if err := d.stopOldWriter(ctx, p); err != nil {
		return fmt.Errorf("fence: %w, %s", err, noWriterNote)
	}
	if out, err := d.query(ctx, p.NodeID, id, promoteSQL); err != nil || out != "t" {
		if err == nil {
			err = fmt.Errorf("pg_promote returned %q before the timeout", out)
		}
		return fmt.Errorf("promote: %w, %s", err, noWriterNote)
	}
	rec, err = d.query(ctx, p.NodeID, id, "SELECT pg_is_in_recovery()")
	if err != nil || rec != "f" {
		if err == nil {
			err = errors.New("the replica is still in recovery")
		}
		return fmt.Errorf("verify: %w, %s", err, noWriterNote)
	}
	if err := d.moveData(ctx, p, id); err != nil {
		return fmt.Errorf("move data: %w, %s", err, noWriterNote+"; the promoted data is in volume "+d.ReplicaVolume(p.Database, p.Zone)+" on node "+nodeLabel(p.NodeID)+" and nothing was deleted")
	}
	if err := d.Catalog.PromoteCopy(ctx, p.Database, p.NodeID, epoch); err != nil {
		return fmt.Errorf("record: the replica is promoted, its data was copied to the managed volume and the old writer is stopped, but the store still names no writer: %w", err)
	}
	slog.Info("replica promoted", slog.String("database", p.Database), slog.String("node", p.NodeID))
	return nil
}

// moveData stops the promoted container and copies its data to the volume the managed database uses.
// The old container and its volume are kept for the operator to remove.
func (d *Driver) moveData(ctx context.Context, p store.DatabasePromotion, id string) error {
	if err := d.Host.Stop(ctx, p.NodeID, id); err != nil {
		return fmt.Errorf("stop the promoted container: %w", err)
	}
	if _, still, err := d.Host.Find(ctx, p.NodeID, d.ReplicaName(p.Database, p.Zone)); err != nil || still {
		return errors.New("the promoted container is not confirmed stopped")
	}
	return d.Host.CopyVolume(ctx, p.NodeID, d.ReplicaVolume(p.Database, p.Zone), d.DataVolume(p.Database))
}

func nodeLabel(node string) string {
	if node == "" {
		return "local"
	}
	return node
}

func (d *Driver) checkLag(ctx context.Context, p store.DatabasePromotion, id string) error {
	out, err := d.query(ctx, p.NodeID, id, lagSQL)
	if err != nil {
		return fmt.Errorf("preflight: read replay lag: %w", err)
	}
	lag, perr := strconv.ParseInt(out, 10, 64)
	if perr != nil || lag < 0 {
		return fmt.Errorf("preflight: the replay lag is unknown (%q), refusing to promote", out)
	}
	if limit := d.MaxLagSeconds(ctx); limit > 0 && lag > int64(limit) {
		return fmt.Errorf("preflight: the replica is %d seconds behind, over the %d second limit, refusing to promote", lag, limit)
	}
	return nil
}

// stopOldWriter stops the old writer container and checks it is down; stopping keeps its data and volume.
func (d *Driver) stopOldWriter(ctx context.Context, p store.DatabasePromotion) error {
	node, err := d.Catalog.PrimaryNode(ctx, p.Database)
	if err != nil {
		return fmt.Errorf("find old writer node: %w", err)
	}
	name := d.PrimaryName(p.Database)
	id, running, err := d.Host.Find(ctx, node, name)
	if err != nil {
		return fmt.Errorf("find old writer container: %w", err)
	}
	if id == "" || !running {
		return nil
	}
	if err := d.Host.Stop(ctx, node, id); err != nil {
		return fmt.Errorf("stop old writer: %w", err)
	}
	if _, still, err := d.Host.Find(ctx, node, name); err != nil || still {
		return errors.New("the old writer is not confirmed stopped")
	}
	return nil
}
