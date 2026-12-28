package dbadvisor

import (
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
)

// maxIdentifier is Postgres's identifier length in bytes.
const maxIdentifier = 63

// ErrIndexFix marks a request the catalog does not support.
var ErrIndexFix = errors.New("unsupported index change")

// IndexInfo is what the catalog says about one index.
type IndexInfo struct {
	Definition string
	// Protected is true for primary key, unique and constraint indexes.
	Protected bool
	Valid     bool
	// Used is true once a query has read the index since the statistics were reset.
	Used bool
}

// IndexDefScript reads one index's definition and flags.
func IndexDefScript(schema, index string) string {
	// ref: 1562e5dd5bd1
	return "SELECT pg_get_indexdef(c.oid), (i.indisunique OR i.indisprimary OR EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conindid = c.oid))::int, i.indisvalid::int, (COALESCE(pg_stat_get_numscans(c.oid), 0) > 0)::int" +
		" FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_index i ON i.indexrelid = c.oid" +
		" WHERE n.nspname = " + quoteText(schema) + " AND c.relname = " + quoteText(index) + ";\n"
}

// ParseIndexInfo reads IndexDefScript output, false when there is no such index.
func ParseIndexInfo(out string) (IndexInfo, bool) {
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil || len(rows) != 1 || len(rows[0]) != 4 {
		return IndexInfo{}, false
	}
	return IndexInfo{Definition: rows[0][0], Protected: rows[0][1] == "1", Valid: rows[0][2] == "1", Used: rows[0][3] == "1"}, true
}

// FKColumnsScript reads a foreign key's referencing columns in key order.
func FKColumnsScript(schema, table, constraint string) string {
	return "SELECT a.attname FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace" +
		" JOIN unnest(k.conkey) WITH ORDINALITY AS u(attnum, ord) ON true JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = u.attnum" +
		" WHERE k.contype = 'f' AND n.nspname = " + quoteText(schema) + " AND c.relname = " + quoteText(table) +
		" AND k.conname = " + quoteText(constraint) + " ORDER BY u.ord;\n"
}

// ParseColumns reads FKColumnsScript output.
func ParseColumns(out string) []string {
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return nil
	}
	var cols []string
	for _, r := range rows {
		if len(r) == 1 && r[0] != "" {
			cols = append(cols, r[0])
		}
	}
	return cols
}

// IndexName is the name of an index added for cols of table.
func IndexName(table string, cols []string) string {
	name := "lr_idx_" + table + "_" + strings.Join(cols, "_")
	if len(name) > maxIdentifier {
		name = strings.ToValidUTF8(name[:maxIdentifier], "")
	}
	return name
}

// CreateIndexScript builds an index without blocking writes.
func CreateIndexScript(schema, table, name string, cols []string) string {
	return "CREATE INDEX CONCURRENTLY " + QuoteIdent(name) + " ON " + qualified(schema, table) + " (" + quoteList(cols) + ");\n"
}

// DropIndexScript drops an index without blocking writes.
func DropIndexScript(schema, index string) string {
	return "DROP INDEX CONCURRENTLY IF EXISTS " + qualified(schema, index) + ";\n"
}

// RecreateIndexScript rebuilds a dropped index from its stored catalog definition.
func RecreateIndexScript(definition string) (string, error) {
	rest, ok := strings.CutPrefix(definition, "CREATE INDEX ")
	if !ok {
		return "", fmt.Errorf("%w: not a plain index definition", ErrIndexFix)
	}
	return "CREATE INDEX CONCURRENTLY " + rest + ";\n", nil
}
