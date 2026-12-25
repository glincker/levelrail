package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// csvImportEscapeFactor leaves room for JSON escapes of quotes and line breaks in the CSV text.
const csvImportEscapeFactor = 2

type databaseCSVImportRequest struct {
	CSV string `json:"csv"`
	// Delimiter is a comma, semicolon, tab or pipe; empty means comma.
	Delimiter string `json:"delimiter,omitempty"`
	// NoHeader treats the first line as data and names the file's columns 1, 2 and so on.
	NoHeader bool `json:"no_header,omitempty"`
	// EmptyText keeps an empty cell as empty text instead of NULL.
	EmptyText bool `json:"empty_text,omitempty"`
	// Columns maps a file column to a table column, "" skips it. Omit it to match equal names.
	Columns map[string]string `json:"columns,omitempty"`
	// DryRun returns the match and the first rows, and changes nothing.
	DryRun bool `json:"dry_run,omitempty"`
	// Confirm must equal the database name unless DryRun is set.
	Confirm string `json:"confirm,omitempty"`
}

type databaseCSVImportResponse struct {
	Applied      bool              `json:"applied"`
	FileColumns  []string          `json:"file_columns"`
	TableColumns []string          `json:"table_columns"`
	Columns      map[string]string `json:"columns"`
	Rows         int               `json:"rows"`
	// Sample holds the first rows of the file, on a dry run only.
	Sample [][]string `json:"sample,omitempty"`
	// Inserted is missing when the rows were stored but the database's count could not be read.
	Inserted *int `json:"inserted,omitempty"`
}

// handleImportDatabaseCSV loads a CSV file into one table in one transaction, or with dry_run
// only shows how it matches. It needs root and the database name, like query/write.
func (rt *Router) handleImportDatabaseCSV(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	maxBytes := dbviewer.CSVImportMaxBytesFromEnv(nil)
	req, ok := decodeJSON[databaseCSVImportRequest](w, r, int64(csvImportEscapeFactor*maxBytes+queryBodyMargin))
	if !ok {
		return
	}
	if len(req.CSV) > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is larger than %d bytes, split it into smaller files", maxBytes))
		return
	}
	if !req.DryRun && req.Confirm != desired.Name {
		writeError(w, http.StatusBadRequest, "confirm must equal the database name to import rows")
		return
	}
	schema, table := r.PathValue("schema"), r.PathValue("table")
	plan, err := target.PlanCSVImport(r.Context(), schema, table, dbviewer.CSVImport{
		CSV: req.CSV, Delimiter: req.Delimiter, NoHeader: req.NoHeader, EmptyText: req.EmptyText, Columns: req.Columns,
	})
	if err != nil {
		rt.writeViewerError(w, "api: database csv import plan failed", desired.Name, err)
		return
	}
	resp := databaseCSVImportResponse{FileColumns: plan.FileColumns, TableColumns: plan.TableColumns, Columns: plan.Mapping, Rows: plan.Rows}
	// Only the table and the count reach the trail and the log, never a value.
	summary := fmt.Sprintf("import csv: %d rows", plan.Rows)
	if req.DryRun {
		noteStatement(r, plan.Fingerprint, "review "+summary, 0)
		resp.Sample = plan.Sample
		writeJSON(w, http.StatusOK, resp)
		return
	}
	noteStatement(r, plan.Fingerprint, summary, 0)
	inserted, err := target.ApplyCSVImport(r.Context(), plan)
	viewerOverviews.invalidate(desired.Name)
	status := http.StatusOK
	switch {
	case errors.Is(err, dbviewer.ErrNotAllowed):
		status = http.StatusBadRequest
	case err != nil:
		status = queryErrorStatus(err)
	default:
		noteStatement(r, plan.Fingerprint, summary, max(inserted, 0))
	}
	rt.recordWriteAuditPath(r, desired.Name,
		"/tables/"+url.PathEscape(schema)+"/"+url.PathEscape(table)+"/rows/import#"+plan.Fingerprint, status)
	rt.logger.Info("api: database csv import", slog.String("database", desired.Name),
		slog.String("fingerprint", plan.Fingerprint), slog.Int("rows", plan.Rows), slog.Int("status", status))
	if err != nil {
		rt.writeViewerError(w, "api: database csv import failed", desired.Name, err)
		return
	}
	resp.Applied = true
	if inserted >= 0 {
		resp.Inserted = &inserted
	}
	writeJSON(w, http.StatusOK, resp)
}
