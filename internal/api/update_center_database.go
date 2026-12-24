package api

import (
	"cmp"
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbparams"
	"github.com/glincker/levelrail/internal/dbupgrade"
)

type databaseUpdateInput struct {
	overview dbupgrade.Overview
	// urgent is a security release or an end of life line.
	urgent      bool
	mayApply    bool
	badParams   []string
	backupAt    *time.Time
	backupFresh time.Duration
	now         time.Time
}

type databaseUpdatePlan struct {
	target                  string
	lowRisk, canApply, bulk bool
	skip                    string
}

// inPlaceTarget prefers the newest patch, then the newest minor; a major is never offered here.
func inPlaceTarget(targets []dbupgrade.Target) (dbupgrade.Target, bool) {
	// ref: 1e014b1c47e6
	// Targets are sorted by kind, newest first within a kind.
	for _, kind := range []string{dbupgrade.KindPatch, dbupgrade.KindMinor} {
		for _, t := range targets {
			if t.Kind == kind {
				return t, true
			}
		}
	}
	return dbupgrade.Target{}, false
}

func decideDatabaseUpdate(in databaseUpdateInput) databaseUpdatePlan {
	t, ok := inPlaceTarget(in.overview.Advice.Targets)
	if !ok {
		return databaseUpdatePlan{skip: "no patch or minor version to move to; a major upgrade is done on the database page"}
	}
	// The running release behind a floating tag is unknown, so neither is the size of the move.
	p := databaseUpdatePlan{target: t.Version, lowRisk: t.Kind == dbupgrade.KindPatch && t.Automatic && !in.overview.Advice.Floating && !in.urgent && !t.Security}
	switch {
	case in.overview.Active != nil:
		p.skip = "an upgrade is already running"
	case len(in.overview.Blockers) > 0:
		p.skip = strings.Join(in.overview.Blockers, "; ")
	case len(in.badParams) > 0:
		p.skip = "engine parameters " + strings.Join(in.badParams, ", ") + " are not valid on version " + t.Version
	case !in.mayApply:
		p.skip = "your access cannot upgrade this database"
	default:
		p.canApply = true
		switch {
		case in.urgent || t.Security:
			p.skip = "security or end of life update: apply it on its own"
		case t.Kind != dbupgrade.KindPatch:
			p.skip = "minor version: apply it on its own"
		case !t.Automatic:
			p.skip = cmp.Or(in.overview.Advice.ManualReason, "this engine is upgraded by hand: apply it on its own")
		case in.overview.Advice.Floating:
			p.skip = cmp.Or(in.overview.Advice.Note, "the tag floats, so the running release is unknown: apply it on its own")
		case in.backupAt == nil || in.now.Sub(*in.backupAt) > in.backupFresh:
			p.skip = "no successful backup in the last " + in.backupFresh.String()
		default:
			p.bulk = true
		}
	}
	return p
}

// planDatabaseUpdate fills the target and apply answers from the same checks the upgrade route runs.
func (rt *Router) planDatabaseUpdate(ctx context.Context, it *updateCenterItem, urgent, mayApply bool, window time.Duration) {
	ov, err := rt.dbUpgrader.Overview(ctx, it.ID)
	if err != nil {
		rt.logger.Warn("api: update center: database advice", slog.String("database", it.ID), slog.String("error", err.Error()))
		it.Skip = "upgrade advice could not be read"
		return
	}
	in := databaseUpdateInput{overview: ov, urgent: urgent, mayApply: mayApply, backupFresh: window, now: time.Now()}
	if it.Backup.State == backupStateYes {
		in.backupAt = it.Backup.At
	}
	if t, ok := inPlaceTarget(ov.Advice.Targets); ok {
		if s, isParams := rt.databases.(databaseParamsStore); isParams {
			params, err := s.GetDatabaseEngineParams(ctx, it.ID)
			d, derr := rt.databases.GetDesiredDatabase(ctx, it.ID)
			if err != nil || derr != nil {
				it.Skip = "engine parameters could not be read"
				return
			}
			in.badParams = dbparams.Incompatible(d.Engine, t.Version, params.Applied, rt.paramsLimits(ctx, d))
		}
	}
	p := decideDatabaseUpdate(in)
	it.Target, it.CanApply, it.Bulk, it.Skip = p.target, p.canApply, p.bulk, p.skip
	if p.lowRisk {
		it.Risk = updateRiskLow
	}
}
