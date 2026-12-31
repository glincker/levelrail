package api

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/forms"
)

const (
	inventoryFormatCSV      = "csv"
	inventoryFormatMarkdown = "md"
	inventoryBackupOn       = "on"
	inventoryBackupOff      = "off"
)

var inventoryHeader = []string{"type", "name", "image", "domains", "last_deploy", "backup"}

// inventoryRow holds only what the export may print: never env or secret values.
type inventoryRow struct {
	Type, Name, Image, Domains, LastDeploy, Backup string
}

func (r inventoryRow) cells() []string {
	return []string{r.Type, r.Name, r.Image, r.Domains, r.LastDeploy, r.Backup}
}

// handleExportInventory exports readable apps and databases as CSV or markdown (?format=csv|md).
func (rt *Router) handleExportInventory(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = inventoryFormatCSV
	}
	if format != inventoryFormatCSV && format != inventoryFormatMarkdown {
		writeError(w, http.StatusBadRequest, "format must be csv or md")
		return
	}
	rows, err := rt.inventoryRows(r)
	if err != nil {
		rt.internalError(w, "api: inventory export", err)
		return
	}
	contentType, body := "text/markdown; charset=utf-8", inventoryMarkdown(rows)
	if format == inventoryFormatCSV {
		contentType = "text/csv; charset=utf-8"
		if body, err = inventoryCSV(rows); err != nil {
			rt.internalError(w, "api: inventory export: csv", err)
			return
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="inventory.`+format+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(body))
}

func (rt *Router) inventoryRows(r *http.Request) ([]inventoryRow, error) {
	ctx := r.Context()
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, fmt.Errorf("app visibility: %w", err)
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, fmt.Errorf("database visibility: %w", err)
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("domains: %w", err)
	}
	domains := map[string][]string{}
	for domain, names := range owners {
		for _, name := range names {
			domains[name] = append(domains[name], domain)
		}
	}
	joined := func(name string) string {
		list := domains[name]
		slices.Sort(list)
		return strings.Join(slices.Compact(list), " ")
	}

	deploys := map[string]time.Time{}
	if src, ok := rt.deployAttempts.(latestDeployActivitySource); ok {
		if deploys, err = src.LatestDeployActivity(ctx); err != nil {
			return nil, fmt.Errorf("last deploys: %w", err)
		}
	}
	appBackups, err := rt.appsWithBackup(ctx)
	if err != nil {
		return nil, err
	}

	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var rows []inventoryRow
	for _, s := range services {
		if !canApp(s.Name) {
			continue
		}
		row := inventoryRow{Type: "app", Name: s.Name, Image: s.Image, Domains: joined(s.Name)}
		if at, ok := deploys[s.Name]; ok && !at.IsZero() {
			row.LastDeploy = at.UTC().Format(time.RFC3339)
		}
		if appBackups != nil {
			row.Backup = inventoryBackup(appBackups[s.Name])
		}
		rows = append(rows, row)
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list static sites: %w", err)
	}
	for _, s := range sites {
		if canApp(s.Name) {
			rows = append(rows, inventoryRow{Type: "site", Name: s.Name, Domains: joined(s.Name)})
		}
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		if !canDB(d.Name) {
			continue
		}
		on := !d.BackupPaused && (d.BackupSchedule != "" || d.BaseBackupSchedule != "")
		rows = append(rows, inventoryRow{Type: "database", Name: d.Name, Image: d.Engine + ":" + d.Version, Backup: inventoryBackup(on)})
	}
	slices.SortStableFunc(rows, func(a, b inventoryRow) int {
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return rows, nil
}

// appsWithBackup names apps with a running volume or compose database backup
// schedule. It returns nil when the store cannot tell.
func (rt *Router) appsWithBackup(ctx context.Context) (map[string]bool, error) {
	st, ok := rt.databases.(scheduleOverviewStore)
	if !ok {
		return nil, nil
	}
	on := map[string]bool{}
	vols, err := st.ListScheduledServiceVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("volume backups: %w", err)
	}
	for _, v := range vols {
		if !v.BackupPaused {
			on[v.ServiceName] = true
		}
	}
	compose, err := st.ListScheduledComposeServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("compose backups: %w", err)
	}
	for _, c := range compose {
		if c.Enabled && !c.BackupPaused {
			on[c.App] = true
		}
	}
	return on, nil
}

func inventoryBackup(on bool) string {
	if on {
		return inventoryBackupOn
	}
	return inventoryBackupOff
}

func inventoryCSV(rows []inventoryRow) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write(inventoryHeader); err != nil {
		return "", fmt.Errorf("write header: %w", err)
	}
	for _, r := range rows {
		cells := r.cells()
		for i := range cells {
			cells[i] = forms.CSVCell(cells[i])
		}
		if err := w.Write(cells); err != nil {
			return "", fmt.Errorf("write row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("flush: %w", err)
	}
	return b.String(), nil
}

var markdownCellEscaper = strings.NewReplacer(`\`, `\\`, "|", `\|`, "<", "&lt;", "[", `\[`, "\r", " ", "\n", " ")

func inventoryMarkdown(rows []inventoryRow) string {
	var b strings.Builder
	b.WriteString("| " + strings.Join(inventoryHeader, " | ") + " |\n")
	b.WriteString(strings.Repeat("| --- ", len(inventoryHeader)) + "|\n")
	for _, r := range rows {
		cells := r.cells()
		for i := range cells {
			cells[i] = markdownCellEscaper.Replace(cells[i])
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	return b.String()
}
