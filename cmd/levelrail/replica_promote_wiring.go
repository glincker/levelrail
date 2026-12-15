package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbpromote"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// promoteStopTimeout is the grace the old writer gets to flush before it is stopped.
const promoteStopTimeout = 30 * time.Second

type promoteHost struct {
	client   *docker.Client
	registry *agent.Registry
}

func (h promoteHost) runtime(node string) (docker.Runtime, error) {
	// ref: 9ba6e23dd503
	return execNodeTransport(h.client, h.registry, node)
}

func (h promoteHost) Find(ctx context.Context, node, name string) (string, bool, error) {
	rt, err := h.runtime(node)
	if err != nil {
		return "", false, err
	}
	st, err := rt.InspectByName(ctx, name)
	if err != nil || st == nil {
		return "", false, err
	}
	return st.ID, st.Running, nil
}

func (h promoteHost) Exec(ctx context.Context, node, id string, cmd []string, stdin string) (string, error) {
	rt, err := h.runtime(node)
	if err != nil {
		return "", err
	}
	rc, err := rt.ExecWithInput(ctx, id, cmd, strings.NewReader(stdin))
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	return string(out), err
}

func (h promoteHost) CopyVolume(ctx context.Context, node, from, to string) error {
	rt, err := h.runtime(node)
	if err != nil {
		return err
	}
	return backup.CopyVolumeIntoEmpty(ctx, rt, from, to)
}

func (h promoteHost) Stop(ctx context.Context, node, id string) error {
	rt, err := h.runtime(node)
	if err != nil {
		return err
	}
	return rt.Stop(ctx, id, promoteStopTimeout)
}

type promoteCatalog struct{ db *store.DB }

func (c promoteCatalog) Engine(ctx context.Context, name string) (string, error) {
	d, err := c.db.GetDesiredDatabase(ctx, name)
	if err != nil {
		return "", err
	}
	if d == nil {
		return "", errors.New("database not found")
	}
	return d.Engine, nil
}

func (c promoteCatalog) PrimaryNode(ctx context.Context, name string) (string, error) {
	f, err := c.db.GetDatabaseFence(ctx, name)
	if err != nil || f == nil {
		return "", err
	}
	return f.PrimaryNodeID, nil
}

// promoteDriverAdapter maps the package sentinel to the one the API reports.
type promoteDriverAdapter struct{ d *dbpromote.Driver }

func (a promoteDriverAdapter) PromoteReplica(ctx context.Context, p store.DatabasePromotion) error {
	err := a.d.PromoteReplica(ctx, p)
	if errors.Is(err, dbpromote.ErrNotImplemented) {
		return api.ErrReplicaPromoteNotImplemented
	}
	return err
}

func (c promoteCatalog) FenceWriter(ctx context.Context, name string, expected uint64) (uint64, error) {
	return c.db.FenceDatabaseWriter(ctx, name, expected)
}

func (c promoteCatalog) PromoteCopy(ctx context.Context, name, node string, epoch uint64) error {
	return c.db.PromoteDatabaseCopy(ctx, name, node, epoch)
}

// replicaPromoteOption wires the Postgres promotion driver; other engines keep the not implemented answer.
func replicaPromoteOption(db *store.DB, client *docker.Client, registry *agent.Registry) api.Option {
	settings := runtimesettings.New(db, nil)
	d := &dbpromote.Driver{
		Host:          promoteHost{client: client, registry: registry},
		Catalog:       promoteCatalog{db: db},
		ReplicaName:   database.CopyContainerName,
		PrimaryName:   database.ContainerName,
		ReplicaVolume: database.CopyDataVolumeName,
		DataVolume:    database.DataVolumeName,
		MaxLagSeconds: func(ctx context.Context) int {
			return settings.Limit(ctx, runtimesettings.KeyDatabasePromoteMaxLagSeconds)
		},
	}
	return func(rt *api.Router) { rt.WithReplicaPromoteDriver(promoteDriverAdapter{d: d}) }
}
