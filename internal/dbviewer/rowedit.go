package dbviewer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Row change operations.
const (
	RowUpdate = "update"
	RowInsert = "insert"
	RowDelete = "delete"
)

// EnvRowEditMax caps how many row changes one request may apply.
const EnvRowEditMax = "APP_DB_ROW_EDIT_MAX_CHANGES"

const defaultRowEditMax = 100

// rowChangedMarker is what the Postgres block raises; MySQL has no block outside a routine,
// so its guard fails with rowChangedMySQL (subquery returns more than one row) instead.
const (
	rowChangedMarker = "levelrail_row_changed"
	rowChangedMySQL  = "ERROR 1242"
)

// ErrRowChanged reports that an edited row no longer holds the values the caller saw.
var ErrRowChanged = errors.New("a row changed since it was loaded, or holds a value the viewer cannot show exactly; nothing was applied")

// ErrOutcomeUnknown reports that the edit was sent but no answer came back, so it may have been committed.
var ErrOutcomeUnknown = errors.New("the database did not answer in time, so the changes may or may not be applied; check the data before trying again")

// RowChange is one pending edit. Original is the full row as it was shown (update and
// delete); Values are the new cells (update and insert). A nil cell is SQL NULL.
type RowChange struct {
	Op       string             `json:"op"`
	Original map[string]*string `json:"original,omitempty"`
	Values   map[string]*string `json:"values,omitempty"`
}

// RowEditPlan is the exact SQL a set of changes runs, ready for review.
type RowEditPlan struct {
	Statements   []string
	ReferencedBy string
	Fingerprint  string
	// NoUndo says a deleted row holds binary data the viewer cannot write back.
	NoUndo bool

	table   string
	meta    editTable
	changes []RowChange
}

// RowEditMaxFromEnv is the most row changes one request may carry.
func RowEditMaxFromEnv(lookup func(string) (string, bool)) int {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	return envInt(lookup, EnvRowEditMax, defaultRowEditMax)
}

type editColumn struct {
	name                   string
	pk, generated, autoInc bool
	identityAlways, binary bool
}

type editTable struct {
	cols         []editColumn
	referencedBy string
}

func (m editTable) column(name string) (editColumn, bool) {
	for _, c := range m.cols {
		if c.name == name {
			return c, true
		}
	}
	return editColumn{}, false
}

// PlanRowEdit checks the changes against the table's own catalog and builds their SQL. It changes nothing.
func (t Target) PlanRowEdit(ctx context.Context, schema, table string, changes []RowChange) (RowEditPlan, error) {
	if t.Dialect != DialectPostgres && t.Dialect != DialectMySQL && t.Dialect != DialectMariaDB {
		return RowEditPlan{}, fmt.Errorf("%w: rows cannot be edited on this engine", ErrNotAllowed)
	}
	if !validIdent(schema) || !validIdent(table) {
		return RowEditPlan{}, ErrNotFound
	}
	if systemSchema(schema) {
		return RowEditPlan{}, fmt.Errorf("%w: system tables cannot be edited", ErrNotAllowed)
	}
	if maxChanges := RowEditMaxFromEnv(nil); len(changes) == 0 || len(changes) > maxChanges {
		return RowEditPlan{}, fmt.Errorf("%w: send between 1 and %d changes", ErrNotAllowed, maxChanges)
	}
	meta, err := t.editTable(ctx, schema, table)
	if err != nil {
		return RowEditPlan{}, err
	}
	p := RowEditPlan{table: t.quoteIdent(schema) + "." + t.quoteIdent(table), meta: meta, changes: changes}
	shape := sha256.New()
	_, _ = fmt.Fprintf(shape, "%q\n", p.table)
	seen := map[string]bool{}
	for _, c := range changes {
		if err := t.checkChange(meta, c, seen); err != nil {
			return RowEditPlan{}, err
		}
		_, _ = fmt.Fprintf(shape, "%s %q\n", c.Op, meta.ordered(c.Values))
		if c.Op == RowDelete {
			p.ReferencedBy = meta.referencedBy
			p.NoUndo = p.NoUndo || meta.losesBinary(c.Original)
		}
		p.Statements = append(p.Statements, t.changeSQL(p.table, meta, c))
	}
	p.Fingerprint = hex.EncodeToString(shape.Sum(nil))[:16]
	return p, nil
}

// losesBinary reports a row whose binary cells an insert could not restore.
func (m editTable) losesBinary(original map[string]*string) bool {
	return slices.ContainsFunc(m.cols, func(c editColumn) bool { return c.binary && !c.generated && original[c.name] != nil })
}

func systemSchema(s string) bool {
	switch s = strings.ToLower(s); s {
	case "information_schema", "mysql", "performance_schema", "sys":
		return true
	}
	return strings.HasPrefix(s, "pg_")
}

// ordered lists the columns of values in table order, so the same edit always builds the same SQL.
func (m editTable) ordered(values map[string]*string) []string {
	out := make([]string, 0, len(values))
	for _, c := range m.cols {
		if _, ok := values[c.name]; ok {
			out = append(out, c.name)
		}
	}
	return out
}

func (t Target) checkChange(meta editTable, c RowChange, seen map[string]bool) error {
	switch c.Op {
	case RowUpdate, RowInsert, RowDelete:
	default:
		return fmt.Errorf("%w: op must be update, insert or delete", ErrNotAllowed)
	}
	for _, cells := range []map[string]*string{c.Original, c.Values} {
		for name, v := range cells {
			if _, ok := meta.column(name); !ok {
				return fmt.Errorf("%w: column %q", ErrNotFound, name)
			}
			if v != nil && strings.ContainsRune(*v, 0) {
				return fmt.Errorf("%w: column %q holds a zero byte", ErrNotAllowed, name)
			}
		}
	}
	if c.Op != RowDelete {
		if len(c.Values) == 0 {
			return fmt.Errorf("%w: a change needs at least one value", ErrNotAllowed)
		}
		for name, v := range c.Values {
			if col, _ := meta.column(name); col.generated || (col.binary && v != nil) {
				return fmt.Errorf("%w: column %q is generated or binary and cannot be set here", ErrNotAllowed, name)
			}
		}
	}
	if c.Op == RowInsert {
		return t.checkInsertKey(meta, c)
	}
	key := ""
	for _, col := range meta.cols {
		v, ok := c.Original[col.name]
		if !ok {
			return fmt.Errorf("%w: the original value of column %q is missing", ErrNotAllowed, col.name)
		}
		if col.pk && v != nil {
			key += fmt.Sprintf("%q,", *v)
		}
	}
	if seen[key] {
		return fmt.Errorf("%w: each row may be changed only once per request", ErrNotAllowed)
	}
	seen[key] = true
	return nil
}

// checkInsertKey refuses a MySQL insert whose row could not be found again: there is no RETURNING.
func (t Target) checkInsertKey(meta editTable, c RowChange) error {
	if t.Dialect == DialectPostgres {
		return nil
	}
	for _, col := range meta.cols {
		if col.pk && !col.autoInc && c.Values[col.name] == nil {
			return fmt.Errorf("%w: give a value for the primary key column %q", ErrNotAllowed, col.name)
		}
	}
	return nil
}

// editLiteral quotes one cell so that no server or client setting can change where it ends.
func (t Target) editLiteral(v *string) string {
	if v == nil {
		return "NULL"
	}
	special := strings.ContainsFunc(*v, func(r rune) bool { return r < 0x20 || r == '\\' || r == 0x7f })
	switch {
	case !special:
		return quoteLiteral(*v)
	case t.Dialect == DialectPostgres:
		return "E'" + strings.NewReplacer(`\`, `\\`, `'`, `''`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(*v) + "'"
	}
	return "_utf8mb4 X'" + hex.EncodeToString([]byte(*v)) + "'"
}

// sameCell compares a column with the text the viewer showed: format uses the same output
// function as the page, and MySQL text is compared by bytes so no collation can hide a change.
func (t Target) sameCell(col string, v *string) string {
	q := t.quoteIdent(col)
	shown := "pg_catalog.format('%s', " + q + ") COLLATE \"C\""
	switch {
	case v == nil:
		return q + " IS NULL"
	case t.Dialect != DialectPostgres:
		return "CAST(CAST(" + q + " AS CHAR) AS BINARY) = CAST(" + t.editLiteral(v) + " AS BINARY)"
	case *v == "":
		return q + " IS NOT NULL AND " + shown + " = ''"
	}
	return shown + " = " + t.editLiteral(v)
}

func (t Target) originalWhere(meta editTable, original map[string]*string) string {
	var key, rest []string
	for _, c := range meta.cols {
		if c.pk && original[c.name] != nil {
			key = append(key, t.quoteIdent(c.name)+" = "+t.editLiteral(original[c.name]))
		}
		rest = append(rest, t.sameCell(c.name, original[c.name]))
	}
	return strings.Join(append(key, rest...), " AND ")
}

func (t Target) changeSQL(table string, meta editTable, c RowChange) string {
	names := meta.ordered(c.Values)
	switch c.Op {
	case RowDelete:
		return "DELETE FROM " + table + " WHERE " + t.originalWhere(meta, c.Original)
	case RowUpdate:
		sets := make([]string, 0, len(names))
		for _, n := range names {
			sets = append(sets, t.quoteIdent(n)+" = "+t.editLiteral(c.Values[n]))
		}
		return "UPDATE " + table + " SET " + strings.Join(sets, ", ") + " WHERE " + t.originalWhere(meta, c.Original)
	}
	cols, vals, overriding := make([]string, 0, len(names)), make([]string, 0, len(names)), ""
	for _, n := range names {
		cols, vals = append(cols, t.quoteIdent(n)), append(vals, t.editLiteral(c.Values[n]))
		if col, _ := meta.column(n); col.identityAlways {
			overriding = " OVERRIDING SYSTEM VALUE"
		}
	}
	return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ")" + overriding + " VALUES (" + strings.Join(vals, ", ") + ")"
}

// ApplyRowEdit runs the plan in one transaction: every statement must hit exactly one unchanged
// row or nothing is kept. It returns the reverse changes, or nil when the rows were too large to read back.
func (t Target) ApplyRowEdit(ctx context.Context, p RowEditPlan) ([]RowChange, error) {
	t.Limits = trustedLimits(t.Limits)
	t.Limits.MaxRows = max(t.Limits.MaxRows, len(p.changes)+1)
	res, rowsLost, err := t.runWriteScript(ctx, func(sentinel string) string {
		if t.Dialect == DialectPostgres {
			return t.postgresEditScript(p, sentinel)
		}
		return t.mysqlEditScript(p)
	})
	if err != nil {
		return nil, rowChanged(err)
	}
	if rowsLost || res.Truncated {
		// The client finished cleanly, so the edit is in; only the way back is missing.
		return nil, nil
	}
	return p.reverse(t.Dialect, res), nil
}

// runWriteScript sends a transaction to the database's client and reads its one result.
func (t Target) runWriteScript(ctx context.Context, script func(sentinel string) string) (res Result, rowsLost bool, err error) {
	// A caller that leaves must not cut the edit off half way: its result still has to be audited.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), t.Limits.Timeout+timeoutMargin)
	defer cancel()

	var cmd []string
	sentinel := nullSentinel()
	switch {
	case t.Dialect == DialectPostgres && t.External:
		cmd = postgresExternalCmd(t.Limits, true)
	case t.Dialect == DialectPostgres:
		cmd = postgresCmd(t.Limits, true, false, "")
	case t.External:
		cmd = mysqlExternalCmd(t.Dialect == DialectMariaDB)
	default:
		cmd = mysqlCmd()
	}
	rc, err := t.Exec.ExecWithInput(ctx, t.ContainerID, cmd, strings.NewReader(script(sentinel)))
	if err != nil {
		return Result{}, false, t.writeError(ctx, err)
	}
	defer func() { _ = rc.Close() }()
	var parseErr error
	if t.Dialect == DialectPostgres {
		res, parseErr = parseCSV(rc, sentinel, t.Limits)
	} else {
		res, parseErr = parseXML(rc, t.Limits)
	}
	rowsLost, err = t.settleWrite(ctx, rc, parseErr)
	return res, rowsLost, err
}

// rowChanged names the refusal the edit's own guard raises.
func rowChanged(err error) error {
	var qe *QueryError
	if errors.As(err, &qe) && (strings.Contains(qe.Message, rowChangedMarker) || strings.HasPrefix(qe.Message, rowChangedMySQL)) {
		return ErrRowChanged
	}
	return err
}

func (t Target) postgresEditScript(p RowEditPlan, sentinel string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	tag := "$lr_" + hex.EncodeToString(b) + "$"
	cells := make([]string, 0, len(p.meta.cols))
	for _, c := range p.meta.cols {
		q := t.quoteIdent(c.name)
		cells = append(cells, "CASE WHEN "+q+" IS NOT NULL THEN pg_catalog.format('%s', "+q+") END")
	}
	var s strings.Builder
	if !t.External {
		s.WriteString(postgresQuietLog)
	}
	s.WriteString("\\pset null '" + sentinel + "'\nSET client_encoding TO 'UTF8';\nBEGIN;\nDO " + tag + "\n#variable_conflict use_column\n" +
		"DECLARE lr_row text[]; lr_n bigint; lr_out jsonb := '[]'::jsonb;\nBEGIN\n")
	for _, st := range p.Statements {
		s.WriteString(st + "\nRETURNING ARRAY[" + strings.Join(cells, ", ") + "]::text[] INTO lr_row;\n" +
			"GET DIAGNOSTICS lr_n = ROW_COUNT;\nIF lr_n <> 1 THEN RAISE EXCEPTION '" + rowChangedMarker + "'; END IF;\n" +
			"lr_out := lr_out || pg_catalog.jsonb_build_array(pg_catalog.to_jsonb(lr_row));\n")
	}
	s.WriteString("PERFORM pg_catalog.set_config('levelrail.rows', lr_out::text, true);\nEND " + tag + ";\n" +
		"SELECT pg_catalog.current_setting('levelrail.rows') AS rows;\nCOMMIT;\n")
	return s.String()
}

// mysqlRowGuard fails unless @lr_n is 1, and the client stops at the first error, which rolls back.
const mysqlRowGuard = "SET @lr_ok = (SELECT 1 FROM (SELECT 1 AS n UNION ALL SELECT 2) lr WHERE lr.n = 1 OR @lr_n <> 1);\n"

// mysqlWritePrelude opens the transaction. Strict mode turns a value the column cannot hold
// into an error instead of a silent cut.
func (t Target) mysqlWritePrelude() string {
	s := mysqlLockWaits(t.Limits.Timeout)
	if t.Dialect == DialectMariaDB {
		s += fmt.Sprintf("SET SESSION max_statement_time=%.3f;\n", t.Limits.Timeout.Seconds())
	}
	return s + "SET SESSION sql_mode=CONCAT_WS(',', NULLIF(@@SESSION.sql_mode, ''), 'STRICT_ALL_TABLES');\nSTART TRANSACTION;\n"
}

func (t Target) mysqlEditScript(p RowEditPlan) string {
	names := make([]string, 0, len(p.meta.cols))
	for _, c := range p.meta.cols {
		names = append(names, t.quoteIdent(c.name))
	}
	var s strings.Builder
	s.WriteString(t.mysqlWritePrelude())
	for i, c := range p.changes {
		if c.Op != RowInsert {
			s.WriteString("SELECT COUNT(*) INTO @lr_n FROM " + p.table + " WHERE " + t.originalWhere(p.meta, c.Original) + " FOR UPDATE;\n" + mysqlRowGuard)
		}
		s.WriteString(p.Statements[i] + ";\n")
		if c.Op == RowDelete {
			continue
		}
		if c.Op == RowInsert {
			s.WriteString("SET @lr_id = LAST_INSERT_ID();\n")
		}
		var key []string
		for _, col := range p.meta.cols {
			if !col.pk {
				continue
			}
			v := c.Values[col.name]
			if _, set := c.Values[col.name]; !set && c.Op == RowUpdate {
				v = c.Original[col.name]
			}
			lit := t.editLiteral(v)
			if v == nil {
				lit = "@lr_id"
			}
			key = append(key, t.quoteIdent(col.name)+" = "+lit)
		}
		from := " FROM " + p.table + " WHERE " + strings.Join(key, " AND ")
		s.WriteString("SELECT COUNT(*) INTO @lr_n" + from + ";\n" + mysqlRowGuard + "SELECT " + strings.Join(names, ", ") + from + ";\n")
	}
	s.WriteString("COMMIT;\n")
	return s.String()
}

// reverse builds the changes that restore the edited rows, last one first.
func (p RowEditPlan) reverse(d Dialect, res Result) []RowChange {
	rows := res.Rows
	if d == DialectPostgres {
		rows = nil
		if len(res.Rows) != 1 || json.Unmarshal([]byte(cell(res.Rows[0], 0)), &rows) != nil {
			return nil
		}
	}
	out := make([]RowChange, 0, len(p.changes))
	next := 0
	for _, c := range p.changes {
		if c.Op == RowDelete {
			if d == DialectPostgres {
				next++
			}
			if p.meta.losesBinary(c.Original) {
				return nil
			}
			values := map[string]*string{}
			for _, col := range p.meta.cols {
				if !col.generated {
					values[col.name] = c.Original[col.name]
				}
			}
			out = append(out, RowChange{Op: RowInsert, Values: values})
			continue
		}
		if next >= len(rows) || len(rows[next]) != len(p.meta.cols) {
			return nil
		}
		after := make(map[string]*string, len(p.meta.cols))
		for i, col := range p.meta.cols {
			after[col.name] = rows[next][i]
		}
		next++
		if c.Op == RowInsert {
			out = append(out, RowChange{Op: RowDelete, Original: after})
			continue
		}
		values := make(map[string]*string, len(c.Values))
		for name := range c.Values {
			values[name] = c.Original[name]
		}
		out = append(out, RowChange{Op: RowUpdate, Original: after, Values: values})
	}
	slices.Reverse(out)
	return out
}

func pgEditTableSQL(schema, table string) string {
	return `SELECT a.attname, EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY (i.indkey)) AS pk,
 COALESCE(pg_catalog.to_jsonb(a)->>'attgenerated', '') AS generated, COALESCE(pg_catalog.to_jsonb(a)->>'attidentity', '') AS identity, c.relkind AS kind,
 (SELECT COALESCE(string_agg(DISTINCT con.conrelid::regclass::text, ', '), '') FROM pg_constraint con WHERE con.confrelid = c.oid AND con.contype = 'f') AS refs
FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = ` + quoteLiteral(schema) + ` AND c.relname = ` + quoteLiteral(table) + ` AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`
}

func mysqlEditTableSQL(schema, table string) string {
	return `SELECT c.column_name, IF(c.column_key = 'PRI', 't', 'f') AS pk, c.extra, c.data_type, t.table_type, COALESCE(e.transactions, '') AS tx,
 COALESCE((SELECT GROUP_CONCAT(DISTINCT CONCAT(k.table_schema, '.', k.table_name) SEPARATOR ', ') FROM information_schema.key_column_usage k
   WHERE k.referenced_table_schema = c.table_schema AND k.referenced_table_name = c.table_name), '') AS refs
FROM information_schema.columns c
JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
LEFT JOIN information_schema.engines e ON e.engine = t.engine
WHERE c.table_schema = ` + quoteLiteral(schema) + ` AND c.table_name = ` + quoteLiteral(table) + ` ORDER BY c.ordinal_position`
}

// editTable is insertTable for changes to existing rows, which only a primary key can address.
func (t Target) editTable(ctx context.Context, schema, table string) (editTable, error) {
	m, err := t.insertTable(ctx, schema, table)
	if err == nil && !slices.ContainsFunc(m.cols, func(c editColumn) bool { return c.pk }) {
		return editTable{}, fmt.Errorf("%w: this table has no primary key, so a row cannot be addressed safely", ErrNotAllowed)
	}
	return m, err
}

// insertTable reads what a write needs to know, and refuses relations whose changes cannot be rolled back.
func (t Target) insertTable(ctx context.Context, schema, table string) (editTable, error) {
	sql := mysqlEditTableSQL(schema, table)
	if t.Dialect == DialectPostgres {
		sql = pgEditTableSQL(schema, table)
	}
	res, err := t.RunTrusted(ctx, sql)
	if err != nil {
		return editTable{}, err
	}
	if len(res.Rows) == 0 {
		return editTable{}, ErrNotFound
	}
	if res.Truncated {
		return editTable{}, fmt.Errorf("%w: this table has too many columns to edit here", ErrNotAllowed)
	}
	var m editTable
	isTable, transactional := false, true
	for _, r := range res.Rows {
		c := editColumn{name: cell(r, 0), pk: cell(r, 1) == "t"}
		if !validIdent(c.name) {
			return editTable{}, fmt.Errorf("%w: a column name of this table cannot be quoted safely", ErrNotAllowed)
		}
		if t.Dialect == DialectPostgres {
			c.generated, c.identityAlways = cell(r, 2) != "", cell(r, 3) == "a"
			isTable = cell(r, 4) == "r" || cell(r, 4) == "p"
			m.referencedBy = cell(r, 5)
		} else {
			extra := strings.ToUpper(cell(r, 2))
			c.autoInc = strings.Contains(extra, "AUTO_INCREMENT")
			c.generated = strings.Contains(extra, "STORED GENERATED") || strings.Contains(extra, "VIRTUAL") || strings.Contains(extra, "PERSISTENT")
			c.binary = mysqlBinaryType(cell(r, 3))
			isTable = strings.EqualFold(cell(r, 4), "BASE TABLE")
			transactional = strings.EqualFold(cell(r, 5), "YES")
			m.referencedBy = cell(r, 6)
		}
		m.cols = append(m.cols, c)
	}
	switch {
	case !isTable:
		return editTable{}, fmt.Errorf("%w: only tables can be edited", ErrNotAllowed)
	case !transactional:
		return editTable{}, fmt.Errorf("%w: this table's storage engine has no transactions, so an edit could not be rolled back", ErrNotAllowed)
	}
	return m, nil
}

// mysqlBinaryType reports types whose bytes the text result cannot carry.
func mysqlBinaryType(dataType string) bool {
	d := strings.ToLower(dataType)
	switch d {
	case "bit", "geometry", "point", "linestring", "polygon", "multipoint", "multilinestring", "multipolygon", "geometrycollection", "geomcollection", "vector":
		return true
	}
	return strings.Contains(d, "blob") || strings.Contains(d, "binary")
}
