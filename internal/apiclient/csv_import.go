package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// DatabaseCSVImport mirrors the body of POST /api/v1/databases/{name}/tables/{schema}/{table}/rows/import.
type DatabaseCSVImport struct {
	CSV       string            `json:"csv"`
	Delimiter string            `json:"delimiter,omitempty"`
	NoHeader  bool              `json:"no_header,omitempty"`
	EmptyText bool              `json:"empty_text,omitempty"`
	Columns   map[string]string `json:"columns,omitempty"`
	DryRun    bool              `json:"dry_run,omitempty"`
	Confirm   string            `json:"confirm,omitempty"`
}

// DatabaseCSVImportResult says how the file matched and, once applied, how many rows were stored.
type DatabaseCSVImportResult struct {
	Applied      bool              `json:"applied"`
	FileColumns  []string          `json:"file_columns"`
	TableColumns []string          `json:"table_columns"`
	Columns      map[string]string `json:"columns"`
	Rows         int               `json:"rows"`
	Sample       [][]string        `json:"sample,omitempty"`
	Inserted     *int              `json:"inserted,omitempty"`
}

// ImportDatabaseCSV loads a CSV file into one table, or previews it when DryRun is set.
func (c *Client) ImportDatabaseCSV(ctx context.Context, name, schema, table string, in DatabaseCSVImport) (DatabaseCSVImportResult, error) {
	var out DatabaseCSVImportResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+url.PathEscape(name)+"/tables/"+url.PathEscape(schema)+"/"+url.PathEscape(table)+"/rows/import", in, &out)
	return out, err
}
