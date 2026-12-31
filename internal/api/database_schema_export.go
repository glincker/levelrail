package api

import (
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/dbviewer"
)

const (
	schemaFormatMarkdown = "markdown"
	schemaFormatMermaid  = "mermaid"
)

// handleExportDatabaseSchema exports tables and foreign keys as markdown or mermaid: structure only, no rows or defaults.
func (rt *Router) handleExportDatabaseSchema(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = schemaFormatMarkdown
	}
	if format != schemaFormatMarkdown && format != schemaFormatMermaid {
		writeError(w, http.StatusBadRequest, "format must be markdown or mermaid")
		return
	}
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	nodes, err := target.Schema(r.Context())
	if err != nil {
		rt.writeViewerError(w, "api: database schema export failed", desired.Name, err)
		return
	}
	fks, err := target.ForeignKeys(r.Context())
	if err != nil {
		rt.writeViewerError(w, "api: database schema export: foreign keys failed", desired.Name, err)
		return
	}
	body, file, contentType := dbviewer.SchemaMarkdown(desired.Name, nodes, fks), desired.Name+"-schema.md", "text/markdown; charset=utf-8"
	if format == schemaFormatMermaid {
		body, file, contentType = dbviewer.SchemaMermaid(nodes, fks), desired.Name+"-schema.mmd", "text/plain; charset=utf-8"
	}
	writeAttachment(w, contentType, file, body)
}

func writeAttachment(w http.ResponseWriter, contentType, file, body string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(body))
}
