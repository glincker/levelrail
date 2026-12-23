package api

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/store"
)

const (
	gapKindControlPlane = "control_plane"
	gapKindDatabase     = "database"
	gapKindExternalApp  = "external_app"

	gapReasonOff               = "off"
	gapReasonNotConfigured     = "not_configured"
	gapReasonSameDisk          = "same_disk"
	gapReasonFailing           = "failing"
	gapReasonEngineUnsupported = "engine_unsupported"
	gapReasonUnmanaged         = "unmanaged"

	gapActionEnable = "enable"
	gapActionSetup  = "setup"
	gapActionReview = "review"
	gapActionNone   = "none"
)

// coverageGapResource is data no resource row stands for, so no schedule covers it.
type coverageGapResource struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
	Action string `json:"action"`
}

// targetOnSameDisk is true for a local directory target on the data directory's disk.
func (rt *Router) targetOnSameDisk(t store.BackupTarget) bool {
	// ref: f2c116e56b0c
	if !strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme) {
		return false
	}
	root := backup.ResolvedLocalRoot()
	if root == "" || rt.dataDir == "" {
		return true
	}
	return diskfree.SameDevice(rt.dataDir, filepath.Join(root, t.Bucket))
}

// onlySameDisk is true when losing this server's disk would lose every destination.
func (rt *Router) onlySameDisk(targets []store.BackupTarget) bool {
	for _, t := range targets {
		if !rt.targetOnSameDisk(t) {
			return false
		}
	}
	return len(targets) > 0
}

func (rt *Router) controlPlaneGap(r *http.Request, targets []store.BackupTarget) (coverageGapResource, bool) {
	gap := coverageGapResource{Kind: gapKindControlPlane, Action: gapActionSetup}
	if rt.cpDR == nil {
		return gap, false
	}
	st, err := rt.cpDR.Status(r.Context())
	if err != nil {
		rt.logger.Warn("api: backup gaps: control plane status failed", slog.String("error", err.Error()))
		return gap, false
	}
	switch {
	case st.Enabled:
		for _, t := range targets {
			if t.ID == st.TargetID && rt.targetOnSameDisk(t) {
				gap.Reason = gapReasonSameDisk
				return gap, true
			}
		}
		if st.LastBackupAt == nil && st.LastBackupError != "" {
			gap.Reason, gap.Action = gapReasonFailing, gapActionReview
			return gap, true
		}
		return gap, false
	case st.Configured:
		gap.Reason, gap.Action = gapReasonOff, gapActionEnable
	default:
		gap.Reason = gapReasonNotConfigured
	}
	return gap, true
}

// coverageGaps lists what is not backed up beyond the resource rows. Instance
// wide entries are withheld from a caller who cannot see every resource.
func (rt *Router) coverageGaps(r *http.Request, targets []store.BackupTarget, hidden bool) ([]coverageGapResource, error) {
	ctx := r.Context()
	gaps := []coverageGapResource{}
	instance := !hidden && callerIsInstance(r)
	if instance {
		if g, ok := rt.controlPlaneGap(r, targets); ok {
			gaps = append(gaps, g)
		}
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
		if !store.EngineSupportsBackups(d.Engine) && canSeeDB(d.Name) {
			gaps = append(gaps, coverageGapResource{Kind: gapKindDatabase, Name: d.Name, Reason: gapReasonEngineUnsupported, Action: gapActionNone})
		}
	}
	// External apps are host admin only, the same rule their own routes apply.
	if _, restricted := rt.restrictedAgent(r); !instance || rt.externalApps == nil || restricted || rt.callerIsAgent(r) {
		return gaps, nil
	}
	apps, err := rt.externalApps.ListExternalApps(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		gaps = append(gaps, coverageGapResource{Kind: gapKindExternalApp, Name: a.Name, Reason: gapReasonUnmanaged, Action: gapActionReview})
	}
	return gaps, nil
}
