package dbschema

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// mysqlRowsPerObject bounds the catalog rows one object may contribute.
const mysqlRowsPerObject = 40

const (
	mysqlColumnsSQL = `SELECT c.TABLE_SCHEMA, c.TABLE_NAME, c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE, c.COLUMN_DEFAULT, c.EXTRA, c.GENERATION_EXPRESSION
FROM information_schema.COLUMNS c JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
WHERE c.TABLE_SCHEMA = DATABASE() AND t.TABLE_TYPE = 'BASE TABLE' ORDER BY c.TABLE_NAME, c.ORDINAL_POSITION`
	mysqlIndexesSQL = `SELECT TABLE_NAME, INDEX_NAME, CONCAT(IF(MIN(NON_UNIQUE) = 0, 'UNIQUE ', ''), MIN(INDEX_TYPE), ' (', GROUP_CONCAT(COALESCE(COLUMN_NAME, '<expr>') ORDER BY SEQ_IN_INDEX), ')')
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND INDEX_NAME <> 'PRIMARY' GROUP BY TABLE_NAME, INDEX_NAME ORDER BY TABLE_NAME, INDEX_NAME`
	mysqlConstraintsSQL = `SELECT TABLE_NAME, CONSTRAINT_NAME, IF(CONSTRAINT_NAME = 'PRIMARY', 'p', 'f'),
CONCAT(IF(CONSTRAINT_NAME = 'PRIMARY', 'PRIMARY KEY', 'FOREIGN KEY'), ' (', GROUP_CONCAT(COLUMN_NAME ORDER BY ORDINAL_POSITION), ')',
  COALESCE(CONCAT(' REFERENCES ', MIN(REFERENCED_TABLE_NAME), ' (', GROUP_CONCAT(REFERENCED_COLUMN_NAME ORDER BY ORDINAL_POSITION), ')'), ''))
FROM information_schema.KEY_COLUMN_USAGE WHERE TABLE_SCHEMA = DATABASE() AND (CONSTRAINT_NAME = 'PRIMARY' OR REFERENCED_TABLE_NAME IS NOT NULL)
GROUP BY TABLE_NAME, CONSTRAINT_NAME ORDER BY TABLE_NAME, CONSTRAINT_NAME`
	mysqlViewsSQL = `SELECT TABLE_SCHEMA, TABLE_NAME, VIEW_DEFINITION FROM information_schema.VIEWS WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME`
)

// ReadMySQL takes a snapshot of one MySQL or MariaDB database for change tracking.
func ReadMySQL(ctx context.Context, t dbviewer.Target, maxObjects int) (Snapshot, error) {
	// ref: 1c10e63f5e7e
	if t.Dialect != dbviewer.DialectMySQL && t.Dialect != dbviewer.DialectMariaDB {
		return Snapshot{}, ErrUnsupported
	}
	if maxObjects < 1 {
		maxObjects = 1
	}
	t.Limits.MaxRows = maxObjects * mysqlRowsPerObject
	snap := Snapshot{Schemas: []string{}, Tables: []Table{}, Views: []View{}, Sequences: []Sequence{}, Enums: []Enum{}}
	rows := func(query string) ([][]*string, error) {
		res, err := t.RunTrusted(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("dbschema: read mysql catalog: %w", err)
		}
		snap.Truncated = snap.Truncated || res.Truncated
		return res.Rows, nil
	}
	str := func(r []*string, i int) string {
		if i >= len(r) || r[i] == nil {
			return ""
		}
		return *r[i]
	}
	columns, err := rows(mysqlColumnsSQL)
	if err != nil {
		return Snapshot{}, err
	}
	at := map[string]int{}
	for _, r := range columns {
		name := str(r, 1)
		i, ok := at[name]
		if !ok {
			if len(snap.Tables) >= maxObjects {
				snap.Truncated = true
				continue
			}
			i = len(snap.Tables)
			at[name] = i
			snap.Tables = append(snap.Tables, Table{Schema: str(r, 0), Name: name, Columns: []Column{}, Indexes: []Index{}, Constraints: []Constraint{}})
		}
		col := Column{Name: str(r, 2), Type: str(r, 3), Nullable: strings.EqualFold(str(r, 4), "YES"), Default: str(r, 5)}
		if strings.Contains(strings.ToLower(str(r, 6)), "auto_increment") {
			col.Identity = "d"
		}
		if expr := str(r, 7); expr != "" {
			col.Generated, col.Default = "s", expr
		}
		snap.Tables[i].Columns = append(snap.Tables[i].Columns, col)
	}
	indexes, err := rows(mysqlIndexesSQL)
	if err != nil {
		return Snapshot{}, err
	}
	for _, r := range indexes {
		if i, ok := at[str(r, 0)]; ok {
			snap.Tables[i].Indexes = append(snap.Tables[i].Indexes, Index{Name: str(r, 1), Definition: str(r, 2)})
		}
	}
	constraints, err := rows(mysqlConstraintsSQL)
	if err != nil {
		return Snapshot{}, err
	}
	for _, r := range constraints {
		if i, ok := at[str(r, 0)]; ok {
			snap.Tables[i].Constraints = append(snap.Tables[i].Constraints, Constraint{Name: str(r, 1), Type: str(r, 2), Definition: str(r, 3)})
		}
	}
	views, err := rows(mysqlViewsSQL)
	if err != nil {
		return Snapshot{}, err
	}
	for i, r := range views {
		if i >= maxObjects {
			snap.Truncated = true
			snap.Views = snap.Views[:min(len(snap.Views), maxObjects)]
			break
		}
		snap.Views = append(snap.Views, View{Schema: str(r, 0), Name: str(r, 1), Definition: str(r, 2)})
	}
	if snap.Truncated && len(snap.Tables) == 0 {
		return Snapshot{}, fmt.Errorf("dbschema: mysql catalog read was cut at %s rows", strconv.Itoa(t.Limits.MaxRows))
	}
	return snap, nil
}
