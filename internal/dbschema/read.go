package dbschema

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// ErrUnsupported reports an engine the reader has no catalog queries for.
var ErrUnsupported = errors.New("schema diff supports Postgres only")

const systemFilter = `n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%' AND n.nspname NOT LIKE 'pg_temp%'`

// chunk keeps every result cell small however many tables there are.
const chunk = 25

// Both queries are fixed text over the catalogs; only integer caps are interpolated.
func relationsSQL(limit int) string {
	return `WITH sp AS MATERIALIZED (SELECT set_config('search_path', 'pg_catalog', true))
SELECT json_agg(t ORDER BY t.schema, t.name) FROM (
SELECT (row_number() OVER (ORDER BY n.nspname, c.relname) - 1) / ` + strconv.Itoa(chunk) + ` AS chunk,
  n.nspname AS schema, c.relname AS name, c.relkind::text AS kind,
  CASE WHEN c.relkind IN ('r','p') THEN (SELECT COALESCE(json_agg(json_build_object('name', a.attname, 'type', format_type(a.atttypid, a.atttypmod),
      'nullable', NOT a.attnotnull, 'default', COALESCE(pg_get_expr(d.adbin, d.adrelid), ''),
      'identity', COALESCE(NULLIF(a.attidentity::text, ''), ''), 'generated', COALESCE(to_jsonb(a)->>'attgenerated', '')) ORDER BY a.attnum), '[]'::json)
    FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
    WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped) ELSE '[]'::json END AS columns,
  CASE WHEN c.relkind IN ('r','p') THEN (SELECT COALESCE(json_agg(json_build_object('name', ic.relname, 'definition', pg_get_indexdef(i.indexrelid)) ORDER BY ic.relname), '[]'::json)
    FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid
    WHERE i.indrelid = c.oid AND NOT EXISTS (SELECT 1 FROM pg_constraint x WHERE x.conindid = i.indexrelid)) ELSE '[]'::json END AS indexes,
  CASE WHEN c.relkind IN ('r','p') THEN (SELECT COALESCE(json_agg(json_build_object('name', con.conname, 'type', con.contype::text,
      'definition', pg_get_constraintdef(con.oid)) ORDER BY con.conname), '[]'::json)
    FROM pg_constraint con WHERE con.conrelid = c.oid AND con.contype IN ('p','u','c','f')) ELSE '[]'::json END AS constraints,
  CASE WHEN c.relkind IN ('v','m') THEN pg_get_viewdef(c.oid, true) ELSE '' END AS view_definition
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE EXISTS (SELECT 1 FROM sp) AND c.relkind IN ('r','p','v','m') AND ` + systemFilter + `
ORDER BY n.nspname, c.relname LIMIT ` + strconv.Itoa(limit) + `) t GROUP BY t.chunk ORDER BY t.chunk`
}

func sequencesSQL(limit int) string {
	return `SELECT COALESCE(json_agg(json_build_object('schema', n.nspname, 'name', c.relname, 'type', s.seqtypid::regtype::text,
  'start', s.seqstart, 'increment', s.seqincrement, 'min', s.seqmin, 'max', s.seqmax, 'cycle', s.seqcycle) ORDER BY n.nspname, c.relname), '[]'::json)
FROM (SELECT q.* FROM pg_sequence q JOIN pg_class c ON c.oid = q.seqrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE ` + systemFilter + ` AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype = 'i')
  ORDER BY n.nspname, c.relname LIMIT ` + strconv.Itoa(limit) + `) s JOIN pg_class c ON c.oid = s.seqrelid JOIN pg_namespace n ON n.oid = c.relnamespace`
}

// Types an extension owns are left out: CREATE EXTENSION makes them.
func enumsSQL(limit int) string {
	return `SELECT COALESCE(json_agg(json_build_object('schema', e.schema, 'name', e.name, 'labels', e.labels) ORDER BY e.schema, e.name), '[]'::json)
FROM (SELECT n.nspname AS schema, t.typname AS name,
    (SELECT COALESCE(json_agg(l.enumlabel ORDER BY l.enumsortorder), '[]'::json) FROM pg_enum l WHERE l.enumtypid = t.oid) AS labels
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE t.typtype = 'e' AND ` + systemFilter + ` AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')
  ORDER BY n.nspname, t.typname LIMIT ` + strconv.Itoa(limit) + `) e`
}

func schemasSQL(limit int) string {
	return `SELECT COALESCE(json_agg(n.nspname ORDER BY n.nspname), '[]'::json) FROM (SELECT * FROM pg_namespace n WHERE ` + systemFilter + ` ORDER BY n.nspname LIMIT ` + strconv.Itoa(limit) + `) n`
}

type relationRow struct {
	Schema         string       `json:"schema"`
	Name           string       `json:"name"`
	Kind           string       `json:"kind"`
	Columns        []Column     `json:"columns"`
	Indexes        []Index      `json:"indexes"`
	Constraints    []Constraint `json:"constraints"`
	ViewDefinition string       `json:"view_definition"`
}

// Read takes a snapshot of one Postgres database through the viewer's read-only exec path. At most maxObjects
// objects of each kind are read; the snapshot says when it was cut. Credentials stay inside the container.
func Read(ctx context.Context, t dbviewer.Target, maxObjects int) (Snapshot, error) {
	if t.Dialect != dbviewer.DialectPostgres {
		return Snapshot{}, ErrUnsupported
	}
	if maxObjects < 1 {
		maxObjects = 1
	}
	res, err := t.RunTrusted(ctx, relationsSQL(maxObjects+1))
	if err != nil {
		return Snapshot{}, err
	}
	var rows []relationRow
	for _, r := range res.Rows {
		if len(r) == 0 || r[0] == nil {
			continue
		}
		var part []relationRow
		if err := json.Unmarshal([]byte(*r[0]), &part); err != nil {
			return Snapshot{}, fmt.Errorf("dbschema: decode relations: %w", err)
		}
		rows = append(rows, part...)
	}
	snap := Snapshot{Tables: []Table{}, Views: []View{}, Sequences: []Sequence{}, Enums: []Enum{}, Truncated: res.Truncated}
	if len(rows) > maxObjects {
		rows = rows[:maxObjects]
		snap.Truncated = true
	}
	for _, r := range rows {
		if r.Kind == "v" || r.Kind == "m" {
			snap.Views = append(snap.Views, View{Schema: r.Schema, Name: r.Name, Materialized: r.Kind == "m", Definition: r.ViewDefinition})
			continue
		}
		snap.Tables = append(snap.Tables, Table{Schema: r.Schema, Name: r.Name, Columns: r.Columns, Indexes: r.Indexes, Constraints: r.Constraints})
	}
	seq, err := t.RunTrusted(ctx, sequencesSQL(maxObjects+1))
	if err != nil {
		return Snapshot{}, err
	}
	if len(seq.Rows) > 0 && len(seq.Rows[0]) > 0 && seq.Rows[0][0] != nil {
		if err := json.Unmarshal([]byte(*seq.Rows[0][0]), &snap.Sequences); err != nil {
			return Snapshot{}, fmt.Errorf("dbschema: decode sequences: %w", err)
		}
	}
	snap.Truncated = snap.Truncated || seq.Truncated
	if len(snap.Sequences) > maxObjects {
		snap.Sequences, snap.Truncated = snap.Sequences[:maxObjects], true
	}
	enums, err := t.RunTrusted(ctx, enumsSQL(maxObjects+1))
	if err != nil {
		return Snapshot{}, err
	}
	if len(enums.Rows) > 0 && len(enums.Rows[0]) > 0 && enums.Rows[0][0] != nil {
		if err := json.Unmarshal([]byte(*enums.Rows[0][0]), &snap.Enums); err != nil {
			return Snapshot{}, fmt.Errorf("dbschema: decode enums: %w", err)
		}
	}
	snap.Truncated = snap.Truncated || enums.Truncated
	if len(snap.Enums) > maxObjects {
		snap.Enums, snap.Truncated = snap.Enums[:maxObjects], true
	}
	sch, err := t.RunTrusted(ctx, schemasSQL(maxObjects+1))
	if err != nil {
		return Snapshot{}, err
	}
	snap.Schemas = []string{}
	if len(sch.Rows) > 0 && len(sch.Rows[0]) > 0 && sch.Rows[0][0] != nil {
		if err := json.Unmarshal([]byte(*sch.Rows[0][0]), &snap.Schemas); err != nil {
			return Snapshot{}, fmt.Errorf("dbschema: decode schemas: %w", err)
		}
	}
	snap.Truncated = snap.Truncated || sch.Truncated
	if len(snap.Schemas) > maxObjects {
		snap.Schemas, snap.Truncated = snap.Schemas[:maxObjects], true
	}
	return snap, nil
}
