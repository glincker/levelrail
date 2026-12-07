package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/drrunbook"
)

type drRunbookResponse struct {
	GeneratedAt string `json:"generated_at"`
	Markdown    string `json:"markdown"`
}

// handleDRRunbook handles GET /api/v1/control-plane/runbook: a markdown recovery runbook built from
// this install's own apps, databases, backups and drills. ?format=markdown returns the bare text.
func (rt *Router) handleDRRunbook(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup coverage is not configured on this control plane")
		return
	}
	ctx := r.Context()
	now := time.Now().UTC()
	in := drrunbook.Input{GeneratedAt: now}

	if rt.cpDR != nil {
		if st, err := rt.cpDR.Status(ctx); err == nil {
			cp := drrunbook.ControlPlane{
				Configured: st.Configured, InstallID: st.InstallID, TargetName: st.TargetName,
				LastDrillOK: st.LastDrill.OK, LastDrillMilli: st.LastDrill.DurationMs,
			}
			if st.LastBackupAt != nil {
				cp.LastBackupAt = st.LastBackupAt.UTC().Format(time.RFC3339)
			}
			if st.EscrowAckedAt != nil {
				cp.EscrowAckedAt = st.EscrowAckedAt.UTC().Format(time.RFC3339)
			}
			if st.LastDrill.At != nil {
				cp.LastDrillAt = st.LastDrill.At.UTC().Format(time.RFC3339)
			}
			in.ControlPlane = cp
		}
	}

	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.internalError(w, "api: dr runbook: list nodes failed", err)
		return
	}
	for _, n := range nodes {
		in.Nodes = append(in.Nodes, drrunbook.Node{Name: n.Name, Status: string(n.Status)})
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: dr runbook: list apps failed", err)
		return
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: dr runbook: app visibility failed", err)
		return
	}
	for _, s := range services {
		if !canSeeApp(s.Name) {
			continue
		}
		app := drrunbook.App{Name: s.Name, Domains: s.Domains}
		for _, v := range s.Volumes {
			app.Volumes = append(app.Volumes, strings.TrimPrefix(v.Name, "app-"+s.Name+"-"))
		}
		in.Apps = append(in.Apps, app)
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: dr runbook: database visibility failed", err)
		return
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.internalError(w, "api: dr runbook: list databases failed", err)
		return
	}
	for _, d := range dbs {
		if canSeeDB(d.Name) {
			in.Databases = append(in.Databases, drrunbook.Database{Name: d.Name, Engine: d.Engine})
		}
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		rt.internalError(w, "api: dr runbook: list targets failed", err)
		return
	}
	for _, t := range targets {
		in.Targets = append(in.Targets, drrunbook.Target{ID: t.ID, Name: t.Name, Provider: t.Provider})
	}

	rows, _, _, err := rt.callerCoverage(r)
	if err != nil {
		rt.internalError(w, "api: dr runbook: coverage failed", err)
		return
	}
	health, err := rt.backupProtection.Health(ctx)
	if err != nil {
		rt.internalError(w, "api: dr runbook: health failed", err)
		return
	}
	newestSize := map[[3]string]int64{}
	var drills []backup.DrillSummary
	for _, h := range health {
		if h.LastBackup != nil {
			newestSize[[3]string{h.Kind, h.AppName, h.ResourceName}] = h.LastBackup.SizeBytes
		}
		if h.LastVerifiedRestore != nil {
			drills = append(drills, *h.LastVerifiedRestore)
		}
	}
	speed := backup.MeasureThroughput(drills)
	targetsCfg, _, _ := rt.postureTargets(ctx)
	posture, _ := backup.DerivePosture(rows, targetsCfg, now)
	byKey := map[string]backup.PostureRow{}
	for _, p := range posture {
		byKey[backup.PostureKey(p.Kind, p.AppName, p.Name)] = p
	}
	for _, c := range rows {
		if c.Scratch {
			continue
		}
		res := drrunbook.Resource{
			Kind: c.Kind, App: c.AppName, Name: c.Name, State: c.State, TargetID: c.TargetID,
			LastBackupAt: c.LastBackupAt, LastVerifiedAt: c.LastVerifiedAt,
		}
		if p, ok := byKey[backup.PostureKey(c.Kind, c.AppName, c.Name)]; ok {
			res.RPOSeconds, res.RTOSeconds = p.RPOSeconds, p.RTOSeconds
		}
		if size, ok := newestSize[[3]string{c.Kind, c.AppName, c.Name}]; ok {
			if s, ok := backup.EstimateRestoreSeconds(size, speed); ok {
				res.EstimateSeconds = s
			}
		}
		in.Resources = append(in.Resources, res)
	}

	md := drrunbook.Render(in)
	if r.URL.Query().Get("format") == "markdown" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(md))
		return
	}
	writeJSON(w, http.StatusOK, drRunbookResponse{GeneratedAt: now.Format(time.RFC3339), Markdown: md})
}
