package main

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/dbgrowth"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// dbGrowthSource lists running Postgres and MySQL containers on this node; remote node databases are skipped.
type dbGrowthSource struct {
	db      *store.DB
	runtime docker.Runtime
	meshCfg *meshSetup
	logger  *slog.Logger
}

func (s dbGrowthSource) RunningDatabases(ctx context.Context) ([]dbgrowth.Source, error) {
	databases, err := s.db.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	deps := dynamicSourceDeps{meshCfg: s.meshCfg}
	listing := &tickListing{rt: s.runtime}
	var out []dbgrowth.Source
	for _, d := range databases {
		var dialect dbviewer.Dialect
		switch d.Engine {
		case store.EnginePostgres:
			dialect = dbviewer.DialectPostgres
		case store.EngineMySQL:
			dialect = dbviewer.DialectMySQL
		case store.EngineMariaDB:
			dialect = dbviewer.DialectMariaDB
		default:
			continue
		}
		if d.Suspended || runtimeNodeID(deps, d.NodeID) != "" {
			continue
		}
		cs, err := listing.byName(ctx, "db-"+d.Name)
		if err != nil || cs == nil || !cs.Running {
			continue
		}
		out = append(out, dbgrowth.Source{Name: d.Name, Engine: d.Engine, Target: dbviewer.Target{
			Exec: s.runtime, ContainerID: cs.ID, Dialect: dialect,
			Limits: dbviewer.LimitsFromEnv(nil),
		}})
	}
	return out, nil
}

// startDBGrowth runs the size history sampler; the single control plane process owns it and it stops with the boot context.
func (s *bootState) startDBGrowth() {
	if s.apiRouter == nil || s.client == nil {
		return
	}
	rs := s.apiRouter.RuntimeSettings()
	sm := dbgrowth.New(dbGrowthSource{db: s.db, runtime: s.client, meshCfg: s.meshCfg, logger: s.logger}, s.db,
		func() dbgrowth.Config {
			c := rs.DBGrowth(context.Background())
			return dbgrowth.Config{Interval: c.Interval, Retention: c.Retention, MaxObjects: c.MaxObjects, MaxDatabases: c.MaxDatabases, Timeout: c.Timeout}
		}, s.logger)
	startWhenUsed(s.ctx, s.logger, "db growth", anyRows(s.db.ListDesiredDatabases), func() { go sm.Run(s.ctx) })
}
