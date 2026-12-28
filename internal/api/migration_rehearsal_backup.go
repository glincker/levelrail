package api

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

const (
	rehearsalFromBackup = "backup"
	// rehearsalBackupScan is how far back a succeeded backup is looked for.
	rehearsalBackupScan = 50
)

type backupRehearsalResource struct {
	Source   string `json:"source"`
	App      string `json:"app"`
	Database string `json:"database"`
	BackupID string `json:"backup_id"`
	// BackupStartedAt tells how old the restored data is.
	BackupStartedAt string `json:"backup_started_at"`
	// DrillID is where the result is read: GET /api/v1/backups/drills/{id}. Only restore_ok means restored.
	DrillID string `json:"drill_id"`
	Network string `json:"network"`
	Status  string `json:"status"`
}

// startBackupRehearsal restores the newest backup of the app's database into a throwaway server with no
// network. The live database is never touched and no app code runs.
func (rt *Router) startBackupRehearsal(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, req migrationRehearsalRequest) {
	// ref: 415f923ea906
	if rt.refuseAgentBackupRehearsal(w, r) {
		return
	}
	if req.Image != "" || req.DeployID != "" || req.Command != "" || len(req.SkipEnv) > 0 || req.TimeoutSeconds != 0 {
		writeError(w, http.StatusBadRequest, "a rehearsal from a backup only restores it, so send only source and database")
		return
	}
	database, ok := rt.rehearsalDatabase(w, r, svc, req.Database)
	if !ok {
		return
	}
	h, ok := rt.newestOwnBackup(w, r, svc, database)
	if !ok {
		return
	}
	if !rt.authorizeDrillBackup(w, r, h) {
		return
	}
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "restore drills are not configured on this control plane")
		return
	}
	id, err := rt.backupProtection.StartDrill(r.Context(), h.ID)
	if rt.writeDrillStartError(w, err) {
		return
	}
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: start restore failed", err, slog.String("backup_id", h.ID))
		return
	}
	rt.auditBranch(r.Context(), r, auditActionRehearsalStart, map[string]any{"app": svc.Name, "database": database, "backup": h.ID, "drill": id, "source": rehearsalFromBackup})
	writeJSON(w, http.StatusAccepted, backupRehearsalResource{
		Source: rehearsalFromBackup, App: svc.Name, Database: database, BackupID: h.ID, BackupStartedAt: h.StartedAt,
		DrillID: id, Network: "none", Status: "running",
	})
}

// refuseAgentBackupRehearsal keeps agent tokens and linked sessions out until the owner allows them.
func (rt *Router) refuseAgentBackupRehearsal(w http.ResponseWriter, r *http.Request) bool {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: resolve caller", err)
		return true
	}
	if agentNameFrom(r.Context()) != "" || rt.callerIsAgentOrLink(r) || isAgentToken(rec) {
		writeError(w, http.StatusForbidden, "rehearsing from a backup is not available to agent tokens, a person must start it")
		return true
	}
	return false
}

// newestOwnBackup picks the newest succeeded backup of this database. It never falls back to an older
// one, and refuses a backup taken by an earlier database of the same name.
func (rt *Router) newestOwnBackup(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, database string) (store.BackupHistory, bool) {
	var none store.BackupHistory
	db, err := rt.databases.GetDesiredDatabase(r.Context(), database)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: load database failed", err, slog.String("name", database))
		return none, false
	}
	if db.ProjectID != svc.ProjectID {
		writeError(w, http.StatusConflict, "the database is in another project than the app, so its backup is not restored for this app")
		return none, false
	}
	rows, err := rt.backupHistory.ListBackupHistory(r.Context(), database, rehearsalBackupScan, nil)
	if err != nil {
		rt.internalError(w, "api: backup rehearsal: list backups failed", err, slog.String("name", database))
		return none, false
	}
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded || store.IsContinuousCopy(h.ObjectKey) ||
			h.ResourceKind == store.BackupResourceKindVolume || h.DatabaseName != database {
			continue
		}
		if !db.OwnsBackup(h.InstanceID, h.StartedAt) {
			writeError(w, http.StatusConflict, "the newest backup belongs to an earlier database of this name, so it is not restored")
			return none, false
		}
		t, err := rt.backupTargets.GetBackupTarget(r.Context(), h.TargetID)
		if err != nil {
			rt.internalError(w, "api: backup rehearsal: load backup target failed", err, slog.String("backup_id", h.ID))
			return none, false
		}
		if strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme) || strings.HasPrefix(t.Endpoint, backup.AgentEndpointScheme) {
			writeError(w, http.StatusConflict, "restore drills are "+backup.DrillNotApplicable)
			return none, false
		}
		return h, true
	}
	writeError(w, http.StatusNotFound, "no succeeded backup of this database to restore")
	return none, false
}
