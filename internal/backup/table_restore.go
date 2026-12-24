package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// maxPGIdentifier is where Postgres silently cuts a name.
	maxPGIdentifier = 63
	// sealedDumpGrowth is a careful guess at how much a compressed SQL dump grows once loaded.
	sealedDumpGrowth = 4
	// scratchWALBytes is the write ahead log a Postgres server keeps by default.
	scratchWALBytes int64 = 1 << 30
	// tableCopyFactor counts the copied rows once in the table and once in the write ahead log.
	tableCopyFactor = 2
	// maxTableProbeOutput fits the column list of the widest table Postgres allows.
	maxTableProbeOutput = 1 << 20
	// maxPGColumns is the most columns one Postgres table can have.
	maxPGColumns = 1600
	// pgRowOverhead and pgValueOverhead bound the disk a row takes beyond its text form.
	pgRowOverhead, pgValueOverhead = 40, 16

	tableOutcomeTimeout = 30 * time.Second
	tableOutcomePoll    = time.Second
)

// TableRestoreSkips names what a restored table leaves out, for every plan and result.
var TableRestoreSkips = []string{"foreign keys", "primary key and other indexes", "defaults", "check constraints", "triggers", "grants"}

// Table restore errors a caller maps to its own answer.
var (
	ErrTableRestoreName  = errors.New("not a usable table name")
	ErrTableRestoreSpace = errors.New("not enough free disk space for the copy")
)

// TableRestoreSpec names one table of one backup and the new table its rows go to.
type TableRestoreSpec struct {
	BackupID, Schema, Table, NewTable string
}

// TableRestoreLive is the running database the new table is created in.
type TableRestoreLive struct {
	Runtime   docker.Runtime
	Container string
	// Recheck runs right before the write and stops it when the database changed since the plan.
	// family is the table and its partition relatives as the backup has them.
	Recheck func(ctx context.Context, family []TableName) error
}

// TableName is a schema and a table.
type TableName [2]string

// LiveTableFacts is what the running database says before a table restore.
type LiveTableFacts struct {
	SchemaExists   bool `json:"schema_exists"`
	TableExists    bool `json:"table_exists"`
	NewTableExists bool `json:"new_table_exists"`
	// EstimatedRows is the planner's estimate, negative when the table was never analyzed.
	EstimatedRows int64 `json:"estimated_rows"`
	TableBytes    int64 `json:"table_bytes"`
	DatabaseBytes int64 `json:"database_bytes"`
	// Family is the table and its partition relatives, empty when the table is gone.
	Family    []TableName `json:"family"`
	FreeBytes int64       `json:"-"`
}

// Validate refuses names that Postgres would cut or that belong to the system.
func (s TableRestoreSpec) Validate() error {
	// ref: 87d10f97dc9b
	for _, n := range []string{s.Schema, s.Table, s.NewTable} {
		if len(n) > maxPGIdentifier || !pgSafeText(n) {
			return fmt.Errorf("%w: a name has 1 to %d bytes and no backslash or control character", ErrTableRestoreName, maxPGIdentifier)
		}
	}
	if strings.HasPrefix(s.Schema, "pg_") || s.Schema == "information_schema" {
		return fmt.Errorf("%w: %s belongs to the database server", ErrTableRestoreName, s.Schema)
	}
	if s.Table == s.NewTable {
		return fmt.Errorf("%w: the new table needs another name than the original", ErrTableRestoreName)
	}
	return nil
}

// pgSafeText refuses what could mean something to psql or end a quoted SQL string early.
func pgSafeText(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return r == '\\' || unicode.IsControl(r) })
}

// RestoredTableName is table plus suffix, cut to what Postgres keeps.
func RestoredTableName(table, suffix string) string {
	for len(table)+len(suffix) > maxPGIdentifier {
		_, n := utf8.DecodeLastRuneInString(table)
		table = table[:len(table)-n]
	}
	return table + suffix
}

func pgIdent(s string) string   { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func pgLiteral(s string) string { return `'` + strings.ReplaceAll(s, `'`, `''`) + `'` }

func pgQualified(schema, table string) string { return pgIdent(schema) + "." + pgIdent(table) }

// pgCopySession pins every setting that changes how a quoted string or a value is read or written.
const pgCopySession = `SET standard_conforming_strings = on; SET client_encoding = 'UTF8'; SET search_path = ''; SET datestyle = ISO; SET intervalstyle = postgres; SET extra_float_digits = 3; SET statement_timeout = 0`

// pgScript runs statements in one transaction that is rolled back at the first error.
func pgScript(stmts ...string) []string {
	cmd := []string{"sh", "-c", `exec psql --no-password -X -Atq -v ON_ERROR_STOP=1 --single-transaction -U "$POSTGRES_USER" -d "$POSTGRES_USER" "$@"`, "sh", "-c", pgCopySession}
	for _, s := range stmts {
		cmd = append(cmd, "-c", s)
	}
	return cmd
}

var pgFreeCmd = []string{"sh", "-c", `d="${PGDATA:-` + postgresDataMount + `}"; [ -d "$d" ] || d=/var/lib/postgresql; df -Pk "$d" | awk 'NR==2 {print $4}'`}

// pgFailure turns an engine error into a fixed reason: its own text can quote a cell of the table.
func pgFailure(step string, err error) error {
	var exit *docker.ExecExitError
	if !errors.As(err, &exit) {
		return fmt.Errorf("%s: %w", step, err)
	}
	msg := strings.ToLower(exit.Stderr)
	reason := fmt.Sprintf("the database refused it (exit status %d)", exit.ExitCode)
	switch {
	case strings.Contains(msg, "division by zero"):
		reason = "the copy arrived incomplete, so it was undone"
	case strings.Contains(msg, "already exists"):
		reason = "a table with the new name already exists"
	case strings.Contains(msg, "no space left"):
		reason = "the disk is full"
	case strings.Contains(msg, "type ") && strings.Contains(msg, "does not exist"):
		reason = "a column uses a type that no longer exists in the database"
	case strings.Contains(msg, "schema ") && strings.Contains(msg, "does not exist"):
		reason = "the schema no longer exists in the database"
	case strings.Contains(msg, "invalid input value for enum"):
		reason = "a column holds an enum value that the database no longer has"
	case strings.Contains(msg, "read-only transaction"):
		reason = "the database only accepts reads"
	}
	return fmt.Errorf("%s: %s", step, reason)
}

func pgRead(ctx context.Context, rt docker.Runtime, container string, cmd []string) (string, error) {
	rc, err := rt.Exec(ctx, container, cmd)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, maxTableProbeOutput))
	return strings.TrimSpace(string(out)), err
}

func pgFreeBytes(ctx context.Context, rt docker.Runtime, container string) (int64, error) {
	out, err := pgRead(ctx, rt, container, pgFreeCmd)
	if err != nil {
		return 0, pgFailure("read free disk space", err)
	}
	kb, err := strconv.ParseInt(out, 10, 64)
	if err != nil {
		return 0, errors.New("read free disk space: unexpected answer")
	}
	return kb << 10, nil
}

// tableOID selects an ordinary or partitioned table by name.
func tableOID(schema, table string) string {
	return `(SELECT c.oid FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = ` +
		pgLiteral(schema) + ` AND c.relname = ` + pgLiteral(table) + ` AND c.relkind IN ('r', 'p'))`
}

// tableBytes adds up a table and its partitions, without indexes.
func tableBytes(schema, table string) string {
	return `(WITH RECURSIVE t(oid) AS (SELECT ` + tableOID(schema, table) +
		` UNION SELECT i.inhrelid FROM pg_catalog.pg_inherits i JOIN t ON i.inhparent = t.oid) SELECT coalesce(sum(pg_catalog.pg_table_size(t.oid::pg_catalog.regclass)), 0)::bigint FROM t)`
}

// tableFamily lists a table with its partitions and parents as [schema, table] pairs.
func tableFamily(schema, table string) string {
	return `(WITH RECURSIVE t(oid) AS (SELECT ` + tableOID(schema, table) + ` UNION SELECT r.oid FROM t CROSS JOIN LATERAL (` +
		`SELECT inhrelid AS oid FROM pg_catalog.pg_inherits WHERE inhparent = t.oid UNION ALL SELECT inhparent FROM pg_catalog.pg_inherits WHERE inhrelid = t.oid) r) ` +
		`SELECT coalesce(json_agg(json_build_array(n.nspname, c.relname)), '[]'::json) FROM t JOIN pg_catalog.pg_class c ON c.oid = t.oid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace)`
}

// InspectLiveTable reads what a table restore plan shows. It changes nothing.
func InspectLiveTable(ctx context.Context, rt docker.Runtime, container string, s TableRestoreSpec) (LiveTableFacts, error) {
	var f LiveTableFacts
	taken := `EXISTS (SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = ` +
		pgLiteral(s.Schema) + ` AND c.relname = ` + pgLiteral(s.NewTable) + `)`
	out, err := pgRead(ctx, rt, container, pgScript(`SELECT json_build_object(`+
		`'schema_exists', EXISTS (SELECT 1 FROM pg_catalog.pg_namespace WHERE nspname = `+pgLiteral(s.Schema)+`), `+
		`'table_exists', `+tableOID(s.Schema, s.Table)+` IS NOT NULL, `+
		`'new_table_exists', `+taken+`, `+
		`'estimated_rows', coalesce((SELECT reltuples::bigint FROM pg_catalog.pg_class WHERE oid = `+tableOID(s.Schema, s.Table)+`), -1), `+
		`'table_bytes', `+tableBytes(s.Schema, s.Table)+`, `+
		`'family', `+tableFamily(s.Schema, s.Table)+`, `+
		`'database_bytes', pg_catalog.pg_database_size(current_database()))`))
	if err != nil {
		return f, pgFailure("read the database", err)
	}
	if err := json.Unmarshal([]byte(out), &f); err != nil {
		return f, errors.New("read the database: unexpected answer")
	}
	f.FreeBytes, err = pgFreeBytes(ctx, rt, container)
	return f, err
}

// ScratchBytesNeeded estimates the disk a throwaway server needs to load the whole backup.
func ScratchBytesNeeded(databaseBytes int64, bh store.BackupHistory) int64 {
	dump := bh.SizeBytes
	if bh.Codec != "" {
		dump *= sealedDumpGrowth
	}
	return max(databaseBytes, dump) + scratchWALBytes + minDiskSpaceBytes()
}

// CheckTableRestoreSpace refuses a run that cannot fit, before anything is downloaded.
func CheckTableRestoreSpace(f LiveTableFacts, bh store.BackupHistory) error {
	if err := needSpace("the database's server", f.FreeBytes, f.TableBytes*tableCopyFactor+minDiskSpaceBytes()); err != nil {
		return err
	}
	dir := resolveWorkDir("")
	if dir == "" {
		return nil
	}
	free, err := diskFreeFunc(dir)
	if err != nil {
		return nil // the scratch server measures its own disk before it loads anything
	}
	return needSpace("this server", free, ScratchBytesNeeded(f.DatabaseBytes, bh))
}

func needSpace(where string, free, need int64) error {
	if free >= need {
		return nil
	}
	return fmt.Errorf("%w: %s has %d MB free and the copy needs about %d MB", ErrTableRestoreSpace, where, free>>20, need>>20)
}

// pgColumn is one column as the scratch server names it. Type and Mod come from backup content,
// so they are only ever sent to the live database as a quoted string and a number.
type pgColumn struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Mod     int32  `json:"mod"`
	NotNull bool   `json:"not_null"`
}

type scratchTable struct {
	Columns []pgColumn  `json:"columns"`
	Bytes   int64       `json:"bytes"`
	Family  []TableName `json:"family"`
	Rows    int64       `json:"-"`
}

func (t scratchTable) columnList() string {
	names := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		names[i] = pgIdent(c.Name)
	}
	return strings.Join(names, ", ")
}

func (t scratchTable) check(s TableRestoreSpec) error {
	if len(t.Columns) == 0 {
		return fmt.Errorf("the backup has no table %s.%s", s.Schema, s.Table)
	}
	if len(t.Columns) > maxPGColumns || t.Bytes < 0 || t.Rows < 0 {
		return errors.New("the table in the backup reports impossible sizes, nothing was written")
	}
	for _, c := range t.Columns {
		if len(c.Name) > maxPGIdentifier || !pgSafeText(c.Name) || !pgSafeText(c.Type) {
			return errors.New("the table in the backup has a column name or type with a backslash or control character, nothing was written")
		}
	}
	return nil
}

func readScratchTable(ctx context.Context, rt docker.Runtime, container string, s TableRestoreSpec) (scratchTable, error) {
	var t scratchTable
	out, err := pgRead(ctx, rt, container, pgScript(`SELECT json_build_object('bytes', `+tableBytes(s.Schema, s.Table)+`, 'family', `+tableFamily(s.Schema, s.Table)+`, 'columns', coalesce((`+
		`SELECT json_agg(json_build_object('name', a.attname, 'type', pg_catalog.format_type(a.atttypid, NULL), 'mod', a.atttypmod, 'not_null', a.attnotnull) ORDER BY a.attnum) `+
		`FROM pg_catalog.pg_attribute a WHERE a.attnum > 0 AND NOT a.attisdropped AND a.attrelid = `+tableOID(s.Schema, s.Table)+`), '[]'::json))`))
	if err != nil {
		return t, pgFailure("read the table in the backup", err)
	}
	if err := json.Unmarshal([]byte(out), &t); err != nil {
		return t, errors.New("read the table in the backup: unexpected answer")
	}
	if err := t.check(s); err != nil {
		return t, err
	}
	out, err = pgRead(ctx, rt, container, pgScript(`SELECT count(*) FROM `+pgQualified(s.Schema, s.Table)))
	if err != nil {
		return t, pgFailure("count the rows in the backup", err)
	}
	if t.Rows, err = strconv.ParseInt(out, 10, 64); err != nil {
		return t, errors.New("count the rows in the backup: unexpected answer")
	}
	return t, t.check(s)
}

// liveType is a column type as the live database spells and stores it. Width is the most disk a short
// value or element can take. Nested types hold further elements, each after a comma in the text form.
type liveType struct {
	Name   string
	Width  int64
	Nested bool
}

// liveTypes has the live database look up every column type and returns its own spelling of it.
// A type it does not know stops the restore, and so does a domain at any depth: its check runs
// code of the live database on values from the backup.
func liveTypes(ctx context.Context, live TableRestoreLive, t scratchTable) ([]liveType, error) {
	values := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		values[i] = fmt.Sprintf("(%d, %s, %d)", i, pgLiteral(c.Type), c.Mod)
	}
	out, err := pgRead(ctx, live.Runtime, live.Container, pgScript(`SELECT json_agg(json_build_object(`+
		`'type', CASE WHEN v.oid IS NOT NULL THEN pg_catalog.format_type(v.oid, v.mod) END, `+
		`'walk', (WITH RECURSIVE d(oid, mod) AS (SELECT v.oid, v.mod UNION SELECT r.oid, r.mod FROM d CROSS JOIN LATERAL (`+
		`SELECT typelem AS oid, d.mod AS mod FROM pg_catalog.pg_type WHERE oid = d.oid AND typelem <> 0 `+
		`UNION ALL SELECT a.atttypid, a.atttypmod FROM pg_catalog.pg_type y JOIN pg_catalog.pg_attribute a ON a.attrelid = y.typrelid WHERE y.oid = d.oid AND y.typtype = 'c' AND a.attnum > 0 AND NOT a.attisdropped `+
		`UNION ALL SELECT rngsubtype, -1 FROM pg_catalog.pg_range WHERE rngtypid = d.oid) r) `+
		// Older catalogs do not link a multirange to its element type, so one outside pg_catalog is refused whole.
		`SELECT json_build_object('refused', coalesce(bool_or(y.typtype IN ('d', 'p') OR (y.typtype = 'm' AND y.typnamespace <> 'pg_catalog'::pg_catalog.regnamespace)), false), `+
		// character(n) is stored padded, at up to 4 bytes a character. A composite adds a row header.
		`'width', coalesce(max(CASE WHEN y.oid = 'pg_catalog.bpchar'::pg_catalog.regtype THEN greatest(d.mod - 4, 2)::bigint * 4 ELSE greatest(y.typlen, 8) END) + max(CASE WHEN y.typtype = 'c' THEN 32 ELSE 0 END), 0), `+
		`'nested', coalesce(bool_or(y.typtype IN ('c', 'r', 'm') OR (y.typelem <> 0 AND y.typlen = -1)), false)) FROM d JOIN pg_catalog.pg_type y ON y.oid = d.oid)`+
		`) ORDER BY v.n) FROM (SELECT n, pg_catalog.to_regtype(name)::oid AS oid, mod FROM (VALUES `+strings.Join(values, ", ")+`) AS c(n, name, mod)) v`))
	if err != nil {
		return nil, pgFailure("look up the column types", err)
	}
	var found []struct {
		Type *string `json:"type"`
		Walk struct {
			Refused bool  `json:"refused"`
			Width   int64 `json:"width"`
			Nested  bool  `json:"nested"`
		} `json:"walk"`
	}
	if err := json.Unmarshal([]byte(out), &found); err != nil || len(found) != len(t.Columns) {
		return nil, errors.New("look up the column types: unexpected answer")
	}
	types := make([]liveType, len(found))
	for i, f := range found {
		switch {
		case f.Type == nil:
			return nil, fmt.Errorf("column %q uses a type the database does not have, nothing was written", t.Columns[i].Name)
		case f.Walk.Refused:
			return nil, fmt.Errorf("column %q uses a domain or another type that cannot be restored one table at a time; restore the backup as a new database instead", t.Columns[i].Name)
		case !pgSafeText(*f.Type):
			return nil, fmt.Errorf("the type of column %q has a backslash or control character in its name, nothing was written", t.Columns[i].Name)
		}
		types[i] = liveType{Name: *f.Type, Width: f.Walk.Width, Nested: f.Walk.Nested}
	}
	return types, nil
}

// tableComment marks the new table as the work of one run, so its outcome can be looked up later.
func tableComment(id string, s TableRestoreSpec) string {
	return "Copy of " + s.Schema + "." + s.Table + " from backup " + s.BackupID + ", restore " + id
}

// createSQL keeps names, types and NOT NULL only. types is the live database's own spelling. Row level
// security with no policy keeps default grants from opening the copy to roles the original was closed to.
func createSQL(id string, s TableRestoreSpec, t scratchTable, types []liveType) []string {
	cols := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		cols[i] = pgIdent(c.Name) + " " + types[i].Name
		if c.NotNull {
			cols[i] += " NOT NULL"
		}
	}
	name := pgQualified(s.Schema, s.NewTable)
	return []string{
		// Lets tableOutcome see whether this run's transaction is still open.
		`SET application_name = ` + pgLiteral(id),
		`CREATE TABLE ` + name + ` (` + strings.Join(cols, ", ") + `)`,
		`ALTER TABLE ` + name + ` ENABLE ROW LEVEL SECURITY`,
		`REVOKE ALL ON TABLE ` + name + ` FROM PUBLIC`,
		`COMMENT ON TABLE ` + name + ` IS ` + pgLiteral(tableComment(id, s)),
	}
}

// rowMeter ends the stream once it holds more rows or takes more disk than was checked. The live
// side then counts too few rows and undoes the copy.
type rowMeter struct {
	src        io.Reader
	rows, left int64
	rowCost    int64
	// commaCost is charged per comma when a column is nested, since each may start another element.
	commaCost int64
	tripped   atomic.Bool
}

func newRowMeter(src io.Reader, rows, budget int64, types []liveType) *rowMeter {
	m := &rowMeter{src: src, rows: rows, left: budget, rowCost: pgRowOverhead}
	for _, t := range types {
		m.rowCost += pgValueOverhead + t.Width
		if t.Nested {
			m.commaCost = max(m.commaCost, t.Width)
		}
	}
	return m
}

func (m *rowMeter) Read(p []byte) (int, error) {
	n, err := m.src.Read(p)
	rows := int64(bytes.Count(p[:n], []byte{'\n'}))
	m.rows -= rows
	m.left -= int64(n) + rows*m.rowCost
	if m.commaCost > 0 {
		m.left -= int64(bytes.Count(p[:n], []byte{','})) * m.commaCost
	}
	// Postgres escapes a carriage return inside a value, so a raw one only serves to hide rows.
	if m.rows < 0 || m.left < 0 || bytes.IndexByte(p[:n], '\r') >= 0 {
		m.tripped.Store(true)
		return 0, errors.New("the rows from the backup do not match what was checked")
	}
	return n, err
}

// errTableWriteUnsure means the write was cut off without an answer from the database.
var errTableWriteUnsure = errors.New("the connection to the database ended during the write")

// copyTable streams the rows into a new table. One transaction creates, fills and counts it,
// so a stream that stops early leaves nothing behind. budget is the disk the copy may take.
func copyTable(ctx context.Context, from docker.Runtime, scratch string, live TableRestoreLive, id string, s TableRestoreSpec, t scratchTable, types []liveType, budget int64) error {
	cols, name := t.columnList(), pgQualified(s.Schema, s.NewTable)
	src, err := from.Exec(ctx, scratch, pgScript(`COPY (SELECT `+cols+` FROM `+pgQualified(s.Schema, s.Table)+`) TO STDOUT`))
	if err != nil {
		return pgFailure("read the rows from the backup", err)
	}
	defer func() { _ = src.Close() }()
	in := newRowMeter(src, t.Rows, budget, types)
	stmts := append(createSQL(id, s, t, types),
		`COPY `+name+` (`+cols+`) FROM STDIN`,
		// Fails with a division by zero when a row is missing, which undoes the whole script.
		`SELECT 1 / (CASE WHEN (SELECT count(*) FROM `+name+`) = `+strconv.FormatInt(t.Rows, 10)+` THEN 1 ELSE 0 END)`)
	rc, err := live.Runtime.ExecWithInput(ctx, live.Container, pgScript(stmts...), in)
	if err == nil {
		_, err = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
	var exit *docker.ExecExitError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &exit):
		return fmt.Errorf("%w: %w", errTableWriteUnsure, err)
	case in.tripped.Load():
		return errors.New("the backup sent more rows or data than it reported, so the copy was undone")
	}
	return pgFailure("write the new table", err)
}

// tableOutcome asks the database what became of a write that ended without an answer.
func tableOutcome(ctx context.Context, live TableRestoreLive, id string, s TableRestoreSpec) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tableOutcomeTimeout)
	defer cancel()
	name := s.Schema + "." + s.NewTable
	unsure := fmt.Errorf("%w and it is not known whether %s was created: look for it before you run this again", errTableWriteUnsure, name)
	// A transaction that is still open could commit after the look, so it has to end first.
	err := pollUntil(ctx, tableOutcomeTimeout, tableOutcomePoll, func() (bool, error) {
		open, err := pgRead(ctx, live.Runtime, live.Container, pgScript(`SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE application_name = `+pgLiteral(id)))
		return err == nil && open == "0", nil
	})
	if err != nil {
		return unsure
	}
	made, err := pgRead(ctx, live.Runtime, live.Container, pgScript(`SELECT CASE WHEN pg_catalog.obj_description(`+tableOID(s.Schema, s.NewTable)+
		`, 'pg_class') = `+pgLiteral(tableComment(id, s))+` THEN 'yes' ELSE 'no' END`))
	switch {
	case err != nil || (made != "yes" && made != "no"):
		return unsure
	case made == "no":
		return fmt.Errorf("%w, %s was not created", errTableWriteUnsure, name)
	}
	return nil
}

// RunTableRestore loads the backup into a throwaway server, then copies one table into the live
// database under a new name. The original table is never written. It returns the copied row count.
func (r *DrillRunner) RunTableRestore(ctx context.Context, id string, bh store.BackupHistory, s TableRestoreSpec, live TableRestoreLive) (int64, error) {
	runCtx, cancel := context.WithTimeout(ctx, r.timeout())
	defer cancel()
	rows, err := r.restoreTable(runCtx, id, bh, s, live)
	if err != nil && runCtx.Err() != nil {
		r.sweepDrill(context.WithoutCancel(ctx), id)
		if errors.Is(err, errTableWriteUnsure) {
			return 0, err
		}
		return 0, fmt.Errorf("stopped after %s, the limit for restore drills: %w", r.timeout(), runCtx.Err())
	}
	return rows, err
}

func (r *DrillRunner) restoreTable(ctx context.Context, id string, bh store.BackupHistory, s TableRestoreSpec, live TableRestoreLive) (rows int64, err error) {
	if r.Runtime == nil || r.DBRestorer == nil || r.ImageFor == nil || r.DBInfo == nil {
		return 0, errors.New("restoring one table is not configured on this control plane")
	}
	if err := s.Validate(); err != nil {
		return 0, err
	}
	engine, version, err := r.DBInfo(ctx, bh.DatabaseName)
	if err != nil {
		return 0, fmt.Errorf("load the database: %w", err)
	}
	if engine != store.EnginePostgres {
		return 0, fmt.Errorf("restoring one table is not available for %s", engine)
	}
	dest, err := resolveCopyDestination(ctx, r.Store, r.Secrets, bh.TargetID)
	if err != nil {
		return 0, err
	}
	if r.Prober != nil {
		info, err := r.Prober.Head(ctx, dest, bh.ObjectKey)
		if err != nil {
			return 0, fmt.Errorf("check the stored backup: %w", err)
		}
		if state, reason := CheckObject(info, bh); state != ObjectOK {
			return 0, errors.New(reason)
		}
	}

	scratch := drillScratchPrefix + id
	spec := r.scratchSpec(scratch, engine, version, bh.DatabaseName)
	r.hardenScratch(&spec)
	cid, err := r.Runtime.Create(ctx, spec)
	if err != nil {
		return 0, fmt.Errorf("create the scratch server: %w", err)
	}
	defer func() {
		// The next start of the control plane sweeps what stays, so a finished copy is not reported as failed.
		if rerr := removeScratch(context.WithoutCancel(ctx), r.Runtime, cid); rerr != nil {
			r.log().Error("backup: remove table restore scratch container failed", slog.String("container", scratch), slog.String("error", rerr.Error()))
		}
	}()
	if err := r.Runtime.Start(ctx, cid); err != nil {
		return 0, fmt.Errorf("start the scratch server: %w", err)
	}
	facts, err := InspectLiveTable(ctx, live.Runtime, live.Container, s)
	if err != nil {
		return 0, err
	}
	free, err := pgFreeBytes(ctx, r.Runtime, scratch)
	if err != nil {
		return 0, err
	}
	if err := needSpace("this server", free, ScratchBytesNeeded(facts.DatabaseBytes, bh)); err != nil {
		return 0, err
	}
	if err := r.loadScratch(ctx, engine, scratch, dest, bh); err != nil {
		return 0, err
	}
	table, err := readScratchTable(ctx, r.Runtime, scratch, s)
	if err != nil {
		return 0, err
	}

	if live.Recheck != nil {
		if err := live.Recheck(ctx, table.Family); err != nil {
			return 0, err
		}
	}
	types, err := liveTypes(ctx, live, table)
	if err != nil {
		return 0, err
	}
	if free, err = pgFreeBytes(ctx, live.Runtime, live.Container); err != nil {
		return 0, err
	}
	if err := needSpace("the database's server", free, min(table.Bytes, math.MaxInt64/4)*tableCopyFactor+minDiskSpaceBytes()); err != nil {
		return 0, err
	}
	// The backup's own size claim is not trusted, so the stream is held to what the disk can take.
	err = copyTable(ctx, r.Runtime, scratch, live, id, s, table, types, (free-minDiskSpaceBytes())/tableCopyFactor)
	if errors.Is(err, errTableWriteUnsure) {
		// The count is part of the same transaction, so a table that is there is complete.
		err = tableOutcome(ctx, live, id, s)
	}
	if err != nil {
		return 0, err
	}
	return table.Rows, nil
}

// loadScratch restores the whole stored dump and checks it is the object that was uploaded.
func (r *DrillRunner) loadScratch(ctx context.Context, engine, scratch string, dest Destination, bh store.BackupHistory) error {
	hs, err := r.openObject(ctx, dest, bh)
	if err != nil {
		return err
	}
	defer func() { _ = hs.rc.Close() }()
	var src io.Reader = hs
	if bh.Codec != "" {
		plain, err := OpenSealed(hs, bh.Codec, r.Identities)
		if err != nil {
			return err
		}
		defer func() { _ = plain.Close() }()
		src = plain
	}
	tail := &tailCapture{maxBytes: tailCaptureBytes}
	sized := &sizeReader{r: io.TeeReader(src, tail)}
	if err := r.DBRestorer.Restore(ctx, engine, scratch, sized); err != nil {
		return pgFailure("load the backup into the scratch server", err)
	}
	if err := hs.drain(); err != nil {
		return fmt.Errorf("read rest of stored object: %w", err)
	}
	if err := r.checkChecksum(&store.BackupDrill{}, hs, bh); err != nil {
		return err
	}
	if ok, why := validateFormat(engine, nil, tail.bytes(), sized.n); !ok {
		return errors.New(why)
	}
	return nil
}

// StartTableRestore claims a drill slot and runs the restore in the background. done is called
// once with the outcome of this run, after the scratch server is gone.
func (p *Protection) StartTableRestore(ctx context.Context, id string, s TableRestoreSpec, live TableRestoreLive, done func(rows int64, err error)) error {
	if p.Drills == nil {
		return errors.New("restoring one table is not configured on this control plane")
	}
	bh, err := p.Store.GetBackupHistory(ctx, s.BackupID)
	if err != nil {
		return fmt.Errorf("get backup %q: %w", s.BackupID, err)
	}
	release, err := p.Drills.ReserveManual(s.BackupID)
	if err != nil {
		return err
	}
	go func() { //nolint:gosec // a restore outlives the request that started it
		rows, err := p.Drills.RunTableRestore(context.WithoutCancel(ctx), id, bh, s, live)
		release()
		done(rows, err)
	}()
	return nil
}
