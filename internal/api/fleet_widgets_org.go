package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// These widget feeds answer per caller, not per ability set, so they skip the
// shared summary cache and are open to organization members.
func init() {
	tenantRoutes["GET /api/v1/security/findings"] = true
	tenantRoutes["GET /api/v1/security/certificates/expiring"] = true
	tenantRoutes["GET /api/v1/backups/fleet"] = true
}

func (rt *Router) registerFleetWidgetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/security/findings", rt.requireAbility(AbilityRead, rt.handleSecurityFindings))
	mux.HandleFunc("GET /api/v1/security/certificates/expiring", rt.requireAbility(AbilityRead, rt.handleExpiringCertificates))
	mux.HandleFunc("GET /api/v1/backups/fleet", rt.requireAbility(AbilityRead, rt.handleBackupsFleet))
}

const (
	findingsTopApps       = 5
	fleetRunsDefault      = 10
	fleetRunsMax          = 50
	fleetDrillsLookback   = 200
	expiringCertsListSize = 20
)

type findingsAppRow struct {
	App             string             `json:"app"`
	Vulnerabilities supplychain.Counts `json:"vulnerabilities"`
	Secrets         int                `json:"secrets"`
}

type securityFindingsResponse struct {
	// Apps is how many live apps the caller can see and were read.
	Apps            int                `json:"apps"`
	AppsWithFinding int                `json:"apps_with_findings"`
	Vulnerabilities supplychain.Counts `json:"vulnerabilities"`
	// Secrets counts findings not on an allow list, from each app's live release scan.
	Secrets int `json:"secrets"`
	// Truncated is true when more live apps exist than the findings app cap.
	Truncated   bool             `json:"truncated"`
	Top         []findingsAppRow `json:"top"`
	GeneratedAt string           `json:"generated_at"`
}

// foldFindings adds one app's results into the fleet totals.
func foldFindings(out *securityFindingsResponse, rows *[]findingsAppRow, row findingsAppRow) {
	out.Apps++
	c := &out.Vulnerabilities
	c.Critical += row.Vulnerabilities.Critical
	c.High += row.Vulnerabilities.High
	c.Medium += row.Vulnerabilities.Medium
	c.Low += row.Vulnerabilities.Low
	c.Unknown += row.Vulnerabilities.Unknown
	out.Secrets += row.Secrets
	if row.Vulnerabilities.Total() > 0 || row.Secrets > 0 {
		out.AppsWithFinding++
		*rows = append(*rows, row)
	}
}

// topFindingApps orders the worst apps first: critical, high, then secrets.
func topFindingApps(rows []findingsAppRow, n int) []findingsAppRow {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Vulnerabilities.Critical != b.Vulnerabilities.Critical {
			return a.Vulnerabilities.Critical > b.Vulnerabilities.Critical
		}
		if a.Vulnerabilities.High != b.Vulnerabilities.High {
			return a.Vulnerabilities.High > b.Vulnerabilities.High
		}
		if a.Secrets != b.Secrets {
			return a.Secrets > b.Secrets
		}
		return a.App < b.App
	})
	if len(rows) > n {
		rows = rows[:n]
	}
	return rows
}

// handleSecurityFindings handles GET /api/v1/security/findings: vulnerability
// counts by severity and secret scan findings across the live apps the caller can read.
func (rt *Router) handleSecurityFindings(w http.ResponseWriter, r *http.Request) {
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		rt.internalError(w, "api: security findings", errNoDeploymentStore)
		return
	}
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: security findings: visibility", err)
		return
	}
	ctx := r.Context()
	limit := 500
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDashboardFindingsApps)
	}
	rows, _, err := ds.ListDeployments(ctx, store.DeploymentFilter{Live: true, VisibleApps: visible, Limit: limit + 1})
	if err != nil {
		rt.internalError(w, "api: security findings: list live releases", err)
		return
	}
	out := securityFindingsResponse{Top: []findingsAppRow{}, GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(rows) > limit {
		rows, out.Truncated = rows[:limit], true
	}
	ids := make([]string, 0, len(rows))
	for _, d := range rows {
		ids = append(ids, d.Attempt.ID)
	}
	recs := rt.supplyChainRecords(ctx, ids)
	var apps []findingsAppRow
	for _, d := range rows {
		row := findingsAppRow{App: d.Attempt.ServiceName}
		if rec, ok := recs[d.Attempt.ID]; ok && rec.Scan != nil {
			row.Vulnerabilities = rec.Scan.Counts
		}
		row.Secrets = rt.liveSecretFindings(ctx, d.Attempt.ID, row.App)
		foldFindings(&out, &apps, row)
	}
	out.Top = topFindingApps(apps, findingsTopApps)
	writeJSON(w, http.StatusOK, out)
}

// liveSecretFindings counts the open findings of one release scan; a missing scan counts as none.
func (rt *Router) liveSecretFindings(ctx context.Context, attemptID, app string) int {
	if rt.secretScan == nil {
		return 0
	}
	run, err := rt.secretScan.Run(ctx, attemptID)
	if err != nil || run.App != app {
		return 0
	}
	n := 0
	for _, f := range run.Findings {
		if !f.Allowed {
			n++
		}
	}
	return n
}

type expiringCertRow struct {
	Domain   string    `json:"domain"`
	NotAfter time.Time `json:"not_after"`
	DaysLeft int       `json:"days_left"`
	Status   string    `json:"status"`
	Renewal  string    `json:"renewal"`
	Apps     []string  `json:"apps"`
}

type expiringCertsResponse struct {
	WindowDays  int               `json:"window_days"`
	Total       int               `json:"total"`
	Items       []expiringCertRow `json:"items"`
	GeneratedAt string            `json:"generated_at"`
}

// pickExpiring keeps certificates owned by an app that expire inside the
// window, soonest first. Unowned and proxy certificates are instance
// details, so they never reach an organization caller.
func pickExpiring(rows []certificateStatus, windowDays, limit int) (items []expiringCertRow, total int) {
	for _, c := range rows {
		if len(c.Apps) == 0 || c.Source == "proxy" || c.DaysLeft > windowDays {
			continue
		}
		items = append(items, expiringCertRow{Domain: c.Domain, NotAfter: c.NotAfter, DaysLeft: c.DaysLeft, Status: c.Status, Renewal: c.Renewal, Apps: c.Apps})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].NotAfter.Before(items[j].NotAfter) })
	total = len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []expiringCertRow{}
	}
	return items, total
}

// handleExpiringCertificates handles GET /api/v1/security/certificates/expiring:
// certificates of apps the caller can read that expire inside the window setting.
func (rt *Router) handleExpiringCertificates(w http.ResponseWriter, r *http.Request) {
	days := 30
	if rt.runtimeSettings != nil {
		days = rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyDashboardCertWindowDays)
	}
	rows, err := rt.certificateStatuses(r)
	if err != nil {
		rt.internalError(w, "api: expiring certificates failed", err)
		return
	}
	items, total := pickExpiring(rows, days, expiringCertsListSize)
	writeJSON(w, http.StatusOK, expiringCertsResponse{WindowDays: days, Total: total, Items: items, GeneratedAt: time.Now().UTC().Format(time.RFC3339)})
}

type backupFleetRun struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Resource   string `json:"resource"`
	Status     string `json:"status"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	SizeBytes  int64  `json:"size_bytes"`
}

type backupFleetRestore struct {
	// Resources is how many visible resources have at least one restore test.
	Resources int `json:"resources"`
	Passed    int `json:"passed"`
	Failed    int `json:"failed"`
	Running   int `json:"running"`
	// LastAt and LastStatus describe the newest restore test of any visible resource.
	LastAt     string `json:"last_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
}

type backupsFleetResponse struct {
	Runs      []backupFleetRun   `json:"runs"`
	Succeeded int                `json:"succeeded"`
	Failed    int                `json:"failed"`
	Running   int                `json:"running"`
	Restore   backupFleetRestore `json:"restore"`
	// RestoreAvailable is false when this control plane has no restore tests configured.
	RestoreAvailable bool   `json:"restore_available"`
	GeneratedAt      string `json:"generated_at"`
}

func toBackupFleetRun(h store.BackupHistory) backupFleetRun {
	res, kind := h.DatabaseName, store.BackupResourceKindDatabase
	if h.ResourceKind == store.BackupResourceKindVolume {
		res, kind = h.ServiceName+"/"+h.VolumeName, store.BackupResourceKindVolume
	}
	return backupFleetRun{ID: h.ID, Kind: kind, Resource: res, Status: h.Status, StartedAt: h.StartedAt, FinishedAt: h.FinishedAt, SizeBytes: h.SizeBytes}
}

// rollupDrills counts each resource once by its newest restore test. drills
// are newest first and already limited to what the caller may read.
func rollupDrills(drills []store.BackupDrill) backupFleetRestore {
	var out backupFleetRestore
	seen := map[string]bool{}
	for _, d := range drills {
		if out.LastAt == "" {
			out.LastAt, out.LastStatus = d.StartedAt, d.Status
		}
		key := d.ResourceKind + "|" + d.DatabaseName + "|" + d.ServiceName + "|" + d.VolumeName
		if seen[key] {
			continue
		}
		seen[key] = true
		out.Resources++
		switch d.Status {
		case store.DrillStatusPassed:
			out.Passed++
		case store.DrillStatusFailed:
			out.Failed++
		default:
			out.Running++
		}
	}
	return out
}

// handleBackupsFleet handles GET /api/v1/backups/fleet?limit=: the newest backup
// runs across the databases and apps the caller can read, plus a restore test rollup.
func (rt *Router) handleBackupsFleet(w http.ResponseWriter, r *http.Request) {
	limit := fleetRunsDefault
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > fleetRunsMax {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 50")
			return
		}
		limit = n
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: backups fleet: app visibility", err)
		return
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: backups fleet: database visibility", err)
		return
	}
	history, err := rt.pageBackups(r.Context(), limit, nil, canSeeApp, canSeeDB)
	if err != nil {
		rt.internalError(w, "api: backups fleet failed", err)
		return
	}
	out := backupsFleetResponse{Runs: make([]backupFleetRun, 0, len(history)), GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	for _, h := range history {
		out.Runs = append(out.Runs, toBackupFleetRun(h))
		switch h.Status {
		case store.BackupStatusSucceeded:
			out.Succeeded++
		case store.BackupStatusFailed:
			out.Failed++
		default:
			out.Running++
		}
	}
	if rt.backupProtectionStore != nil {
		drills, err := rt.visibleDrills(r)
		if err != nil {
			rt.internalError(w, "api: backups fleet: restore tests", err)
			return
		}
		out.Restore, out.RestoreAvailable = rollupDrills(drills), true
	}
	writeJSON(w, http.StatusOK, out)
}

// visibleDrills returns the newest restore tests the caller may read.
func (rt *Router) visibleDrills(r *http.Request) ([]store.BackupDrill, error) {
	drills, err := rt.backupProtectionStore.ListBackupDrills(r.Context(), "", "", "", fleetDrillsLookback)
	if err != nil {
		return nil, err
	}
	allowed, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		return nil, err
	}
	out := drills[:0:0]
	for _, d := range drills {
		ok, err := allowed(drillResourceRef(d))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, d)
		}
	}
	return out, nil
}
