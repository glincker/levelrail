package datamigrate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

const (
	sqliteImage       = "alpine:3.20"
	sqliteHelperTTL   = "14400"
	sqliteMount       = "/source"
	sqliteSnapshot    = "/tmp/snap.db"
	sqliteListLimit   = 100
	sqliteMaxTables   = 500
	sqliteRemoveAfter = 20 * time.Second
)

var sqlitePsql = []string{"sh", "-c", `exec psql -X -q --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

var sqlitePsqlRows = []string{"sh", "-c", `exec psql -X -q -At --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

// SqliteColumn is one column and the Postgres type chosen for it from the declared type and the data.
type SqliteColumn struct {
	Name       string `json:"name"`
	SqliteType string `json:"sqlite_type"`
	Type       string `json:"postgres_type"`
	NotNull    bool   `json:"not_null,omitempty"`
	Default    string `json:"default,omitempty"`
	Identity   bool   `json:"identity,omitempty"`
	pkOrder    int
}

// SqliteIndex is one index to recreate.
type SqliteIndex struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique,omitempty"`
	Columns []string `json:"columns"`
}

// SqliteForeignKey is one reference, added after the rows.
type SqliteForeignKey struct {
	Columns    []string `json:"columns"`
	Table      string   `json:"table"`
	References []string `json:"references"`
}

// SqliteTable is one table of the plan.
type SqliteTable struct {
	Name        string             `json:"name"`
	Rows        int64              `json:"rows"`
	Columns     []SqliteColumn     `json:"columns"`
	PrimaryKey  []string           `json:"primary_key,omitempty"`
	Indexes     []SqliteIndex      `json:"indexes,omitempty"`
	ForeignKeys []SqliteForeignKey `json:"foreign_keys,omitempty"`
	skipped     []string
}

// SqlitePlan is what a move would create, and what it would leave behind.
type SqlitePlan struct {
	Tables   []SqliteTable `json:"tables"`
	Warnings []string      `json:"warnings,omitempty"`
	// LeftoverSQL recreates by hand what is not moved.
	LeftoverSQL string `json:"leftover_sql,omitempty"`
}

// SqliteSource is a helper holding a consistent snapshot of one database file in a volume.
type SqliteSource struct {
	runtime docker.Runtime
	id      string
}

// ValidateSqliteFile rejects a path that is empty or leaves the volume.
func ValidateSqliteFile(rel string) error {
	// ref: 7ea3dc21d9ed
	clean := path.Clean(rel)
	if strings.TrimSpace(rel) == "" || path.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsAny(rel, "\n\x00") {
		return errors.New("path must be a file inside the volume")
	}
	return nil
}

func startSqliteHelper(ctx context.Context, rt docker.Runtime, volume, script string, args ...string) (string, error) {
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("datamigrate: helper name: %w", err)
	}
	id, err := rt.Create(ctx, docker.ContainerSpec{
		Name:    "sqlitemove-" + hex.EncodeToString(suffix),
		Image:   sqliteImage,
		Command: []string{"sleep", sqliteHelperTTL},
		Volumes: []docker.VolumeMount{{Name: volume, ContainerPath: sqliteMount, ReadOnly: true}},
	})
	if err != nil {
		return "", fmt.Errorf("datamigrate: create sqlite helper: %w", err)
	}
	if err := rt.Start(ctx, id); err != nil {
		removeSqliteHelper(rt, id)
		return "", fmt.Errorf("datamigrate: start sqlite helper: %w", err)
	}
	if _, err := execRead(ctx, rt, id, append([]string{"sh", "-c", script, "sh"}, args...)); err != nil {
		removeSqliteHelper(rt, id)
		return "", err
	}
	return id, nil
}

func removeSqliteHelper(rt docker.Runtime, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), sqliteRemoveAfter)
	defer cancel()
	_ = rt.Remove(ctx, id, true)
}

func execRead(ctx context.Context, rt docker.Runtime, id string, cmd []string) ([]byte, error) {
	rc, err := rt.Exec(ctx, id, cmd)
	if err != nil {
		return nil, fmt.Errorf("datamigrate: exec: %w", err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("datamigrate: exec: %w", err)
	}
	return out, nil
}

// ListSqliteFiles returns database-looking files in a volume.
func ListSqliteFiles(ctx context.Context, rt docker.Runtime, volume string) ([]string, error) {
	id, err := startSqliteHelper(ctx, rt, volume, "true")
	if err != nil {
		return nil, err
	}
	defer removeSqliteHelper(rt, id)
	out, err := execRead(ctx, rt, id, []string{"sh", "-c", `cd ` + sqliteMount + ` && find . -type f \( -name '*.db' -o -name '*.sqlite' -o -name '*.sqlite3' \) | head -n ` + strconv.Itoa(sqliteListLimit)})
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimPrefix(strings.TrimSpace(l), "./"); l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

// OpenSqlite snapshots rel of volume. The app's file is mounted read-only and never written.
func OpenSqlite(ctx context.Context, rt docker.Runtime, volume, rel string) (*SqliteSource, error) {
	if err := ValidateSqliteFile(rel); err != nil {
		return nil, err
	}
	// The path is a shell argument, never part of the script.
	id, err := startSqliteHelper(ctx, rt, volume,
		`apk add --no-cache sqlite >/dev/null 2>&1 && test -f "$1" && sqlite3 "$1" ".backup `+sqliteSnapshot+`"`,
		path.Join(sqliteMount, path.Clean(rel)))
	if err != nil {
		return nil, fmt.Errorf("datamigrate: read %q as a SQLite database: %w", rel, err)
	}
	return &SqliteSource{runtime: rt, id: id}, nil
}

// Close removes the helper and its snapshot.
func (s *SqliteSource) Close() { removeSqliteHelper(s.runtime, s.id) }

func (s *SqliteSource) query(ctx context.Context, sql string, out any) error {
	raw, err := execRead(ctx, s.runtime, s.id, []string{"sqlite3", "-readonly", "-json", sqliteSnapshot, sql})
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("datamigrate: parse sqlite output: %w", err)
	}
	return nil
}

func sqliteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func pgIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// Plan reads the schema and the stored value types and decides the Postgres shape.
func (s *SqliteSource) Plan(ctx context.Context) (SqlitePlan, error) {
	var objects []struct {
		Name string `json:"name"`
		Type string `json:"type"`
		SQL  string `json:"sql"`
	}
	if err := s.query(ctx, `SELECT name, type, COALESCE(sql, '') AS sql FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY rootpage, name`, &objects); err != nil {
		return SqlitePlan{}, err
	}
	plan := SqlitePlan{Tables: []SqliteTable{}}
	indexSQL := map[string]string{}
	for _, o := range objects {
		if o.Type == "index" {
			indexSQL[o.Name] = o.SQL
		}
	}
	var leftover []sqliteLeftover
	for _, o := range objects {
		switch {
		case o.Type == "trigger" || o.Type == "view":
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s %q is not moved: recreate it by hand", o.Type, o.Name))
			leftover = append(leftover, sqliteLeftover{kind: o.Type, name: o.Name, sql: o.SQL})
		case o.Type != "table":
		case strings.HasPrefix(strings.ToUpper(o.SQL), "CREATE VIRTUAL"):
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("virtual table %q is not moved", o.Name))
			leftover = append(leftover, sqliteLeftover{kind: "virtual table", name: o.Name, sql: o.SQL})
		default:
			if len(plan.Tables) >= sqliteMaxTables {
				return SqlitePlan{}, fmt.Errorf("datamigrate: more than %d tables", sqliteMaxTables)
			}
			t, warns, err := s.table(ctx, o.Name)
			if err != nil {
				return SqlitePlan{}, fmt.Errorf("table %q: %w", o.Name, err)
			}
			plan.Tables = append(plan.Tables, t)
			plan.Warnings = append(plan.Warnings, warns...)
			for _, name := range t.skipped {
				leftover = append(leftover, sqliteLeftover{kind: "index", name: name, sql: indexSQL[name]})
			}
		}
	}
	if len(plan.Tables) == 0 {
		return SqlitePlan{}, errors.New("datamigrate: the file has no tables")
	}
	plan.LeftoverSQL = sqliteLeftoverSQL(leftover)
	return plan, nil
}

type columnStats struct {
	Ints, Reals, Texts, Blobs, BadTime, BadJSON int64
}

func (s *SqliteSource) table(ctx context.Context, name string) (SqliteTable, []string, error) {
	t := SqliteTable{Name: name}
	var warns []string
	var cols []struct {
		Name    string  `json:"name"`
		Type    string  `json:"type"`
		NotNull int     `json:"notnull"`
		Default *string `json:"dflt_value"`
		PK      int     `json:"pk"`
	}
	if err := s.query(ctx, "SELECT * FROM pragma_table_info("+sqliteLiteral(name)+")", &cols); err != nil {
		return t, nil, err
	}
	var count []struct {
		N int64 `json:"n"`
	}
	if err := s.query(ctx, "SELECT count(*) AS n FROM "+pgIdent(name), &count); err != nil {
		return t, nil, err
	}
	if len(count) == 1 {
		t.Rows = count[0].N
	}
	for _, c := range cols {
		q := pgIdent(c.Name)
		var st []columnStats
		if err := s.query(ctx, "SELECT COALESCE(SUM(typeof("+q+")='integer'),0) AS Ints, COALESCE(SUM(typeof("+q+")='real'),0) AS Reals, "+
			"COALESCE(SUM(typeof("+q+")='text'),0) AS Texts, COALESCE(SUM(typeof("+q+")='blob'),0) AS Blobs, "+
			"COALESCE(SUM("+q+" IS NOT NULL AND (typeof("+q+")<>'text' OR datetime("+q+") IS NULL)),0) AS BadTime, "+
			"COALESCE(SUM("+q+" IS NOT NULL AND (typeof("+q+")<>'text' OR NOT json_valid("+q+"))),0) AS BadJSON FROM "+pgIdent(name), &st); err != nil {
			return t, nil, err
		}
		var stats columnStats
		if len(st) == 1 {
			stats = st[0]
		}
		col := SqliteColumn{Name: c.Name, SqliteType: c.Type, Type: postgresType(c.Type, stats), NotNull: c.NotNull != 0, pkOrder: c.PK}
		if c.Default != nil {
			if def, ok := postgresDefault(*c.Default, col.Type); ok {
				col.Default = def
			} else {
				warns = append(warns, fmt.Sprintf("default of %s.%s is not moved: %s", name, c.Name, *c.Default))
			}
		}
		t.Columns = append(t.Columns, col)
	}
	t.PrimaryKey = primaryKey(t.Columns)
	if len(t.PrimaryKey) == 1 {
		for i := range t.Columns {
			if t.Columns[i].Name == t.PrimaryKey[0] && strings.EqualFold(t.Columns[i].SqliteType, "INTEGER") && t.Columns[i].Type == "bigint" {
				t.Columns[i].Identity = true
			}
		}
	}
	idx, skipped, iw, err := s.indexes(ctx, name)
	if err != nil {
		return t, nil, err
	}
	t.Indexes, t.skipped, warns = idx, skipped, append(warns, iw...)
	if t.ForeignKeys, err = s.foreignKeys(ctx, name); err != nil {
		return t, nil, err
	}
	return t, warns, nil
}

func primaryKey(cols []SqliteColumn) []string {
	var pk []string
	for order := 1; order <= len(cols); order++ {
		for _, c := range cols {
			if c.pkOrder == order {
				pk = append(pk, c.Name)
			}
		}
	}
	return pk
}

// postgresType picks a type every stored value fits, preferring what the column was declared as.
func postgresType(declared string, s columnStats) string {
	d := strings.ToUpper(declared)
	values := s.Ints + s.Reals + s.Texts + s.Blobs
	numbersOnly := s.Texts == 0
	switch {
	case s.Blobs > 0 || strings.Contains(d, "BLOB"):
		return "bytea"
	case strings.Contains(d, "BOOL"):
		if s.Reals == 0 && numbersOnly {
			return "boolean"
		}
	case strings.Contains(d, "DATE") || strings.Contains(d, "TIME"):
		if values == s.Texts && s.BadTime == 0 {
			if d == "DATE" {
				return "date"
			}
			return "timestamp"
		}
		if values == s.Ints && values > 0 {
			return "bigint"
		}
		return "text"
	case strings.Contains(d, "JSON"):
		if s.BadJSON == 0 {
			return "jsonb"
		}
		return "text"
	case strings.Contains(d, "INT"):
		if numbersOnly && s.Reals == 0 {
			return "bigint"
		}
		if numbersOnly {
			return "double precision"
		}
	case strings.Contains(d, "REAL") || strings.Contains(d, "FLOA") || strings.Contains(d, "DOUB"):
		if numbersOnly {
			return "double precision"
		}
	case strings.Contains(d, "DEC") || strings.Contains(d, "NUMERIC"):
		if numbersOnly {
			return "numeric"
		}
	case d == "" && values > 0 && s.Ints == values:
		return "bigint"
	case d == "" && values > 0 && s.Ints+s.Reals == values:
		return "double precision"
	}
	return "text"
}

var literalDefaultRe = regexp.MustCompile(`^(-?\d+(\.\d+)?|'([^']|'')*')$`)

// postgresDefault keeps only defaults that mean the same thing in both engines.
func postgresDefault(def, pgType string) (string, bool) {
	def = strings.TrimSpace(def)
	switch up := strings.ToUpper(def); {
	case up == "NULL":
		return "NULL", true
	case up == "CURRENT_TIMESTAMP" && (pgType == "timestamp" || pgType == "text"):
		return "CURRENT_TIMESTAMP", true
	case pgType == "boolean" && (def == "0" || up == "FALSE"):
		return "FALSE", true
	case pgType == "boolean" && (def == "1" || up == "TRUE"):
		return "TRUE", true
	case literalDefaultRe.MatchString(def) && pgType != "boolean" && pgType != "bytea":
		return def, true
	}
	return "", false
}

func (s *SqliteSource) indexes(ctx context.Context, table string) ([]SqliteIndex, []string, []string, error) {
	var list []struct {
		Name    string `json:"name"`
		Unique  int    `json:"unique"`
		Origin  string `json:"origin"`
		Partial int    `json:"partial"`
	}
	if err := s.query(ctx, "SELECT * FROM pragma_index_list("+sqliteLiteral(table)+")", &list); err != nil {
		return nil, nil, nil, err
	}
	var out []SqliteIndex
	var skipped, warns []string
	for _, i := range list {
		if i.Origin == "pk" {
			continue
		}
		var cols []struct {
			Name *string `json:"name"`
		}
		if err := s.query(ctx, "SELECT name FROM pragma_index_info("+sqliteLiteral(i.Name)+") ORDER BY seqno", &cols); err != nil {
			return nil, nil, nil, err
		}
		ix := SqliteIndex{Name: i.Name, Unique: i.Unique != 0}
		for _, c := range cols {
			if c.Name != nil {
				ix.Columns = append(ix.Columns, *c.Name)
			}
		}
		if i.Partial != 0 || len(ix.Columns) == 0 || len(ix.Columns) != len(cols) {
			warns = append(warns, fmt.Sprintf("index %q is partial or on an expression and is not moved", i.Name))
			skipped = append(skipped, i.Name)
			continue
		}
		out = append(out, ix)
	}
	return out, skipped, warns, nil
}

func (s *SqliteSource) foreignKeys(ctx context.Context, table string) ([]SqliteForeignKey, error) {
	var rows []struct {
		ID    int     `json:"id"`
		Table string  `json:"table"`
		From  string  `json:"from"`
		To    *string `json:"to"`
	}
	if err := s.query(ctx, "SELECT * FROM pragma_foreign_key_list("+sqliteLiteral(table)+") ORDER BY id, seq", &rows); err != nil {
		return nil, err
	}
	var out []SqliteForeignKey
	last := -1
	for _, r := range rows {
		if r.ID != last {
			out = append(out, SqliteForeignKey{Table: r.Table})
			last = r.ID
		}
		fk := &out[len(out)-1]
		fk.Columns = append(fk.Columns, r.From)
		if r.To != nil {
			fk.References = append(fk.References, *r.To)
		}
	}
	return out, nil
}

func identList(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = pgIdent(n)
	}
	return strings.Join(q, ", ")
}

// SqliteSchemaSQL opens a transaction, replaces the tables an earlier run made and creates them again.
func SqliteSchemaSQL(plan SqlitePlan, previous []string) string {
	var b strings.Builder
	b.WriteString("BEGIN;\nSET client_encoding = 'UTF8';\nSET standard_conforming_strings = on;\n")
	for _, t := range previous {
		b.WriteString("DROP TABLE IF EXISTS " + pgIdent(t) + " CASCADE;\n")
	}
	for _, t := range plan.Tables {
		defs := make([]string, 0, len(t.Columns)+1)
		for _, c := range t.Columns {
			d := pgIdent(c.Name) + " " + c.Type
			if c.Identity {
				d += " GENERATED BY DEFAULT AS IDENTITY"
			} else if c.Default != "" {
				d += " DEFAULT " + c.Default
			}
			if c.NotNull {
				d += " NOT NULL"
			}
			defs = append(defs, d)
		}
		if len(t.PrimaryKey) > 0 {
			defs = append(defs, "PRIMARY KEY ("+identList(t.PrimaryKey)+")")
		}
		b.WriteString("CREATE TABLE " + pgIdent(t.Name) + " (" + strings.Join(defs, ", ") + ");\n")
	}
	return b.String()
}

// SqliteFinishSQL adds indexes, references and sequence positions, then commits.
func SqliteFinishSQL(plan SqlitePlan) string {
	var b strings.Builder
	for _, t := range plan.Tables {
		for _, i := range t.Indexes {
			unique, name := "", i.Name
			if i.Unique {
				unique = "UNIQUE "
			}
			// SQLite's own names are not allowed to be reused, so Postgres picks one.
			if strings.HasPrefix(name, "sqlite_") {
				name = ""
			} else {
				name = pgIdent(name) + " "
			}
			b.WriteString("CREATE " + unique + "INDEX " + name + "ON " + pgIdent(t.Name) + " (" + identList(i.Columns) + ");\n")
		}
	}
	for _, t := range plan.Tables {
		for _, fk := range t.ForeignKeys {
			ref := ""
			if len(fk.References) == len(fk.Columns) {
				ref = " (" + identList(fk.References) + ")"
			}
			// NOT VALID: SQLite does not enforce references unless asked, so old rows may break them.
			b.WriteString("ALTER TABLE " + pgIdent(t.Name) + " ADD FOREIGN KEY (" + identList(fk.Columns) + ") REFERENCES " + pgIdent(fk.Table) + ref + " NOT VALID;\n")
		}
		for _, c := range t.Columns {
			if c.Identity {
				b.WriteString("SELECT setval(pg_get_serial_sequence(" + sqliteLiteral(pgIdent(t.Name)) + ", " + sqliteLiteral(c.Name) + "), COALESCE(MAX(" +
					pgIdent(c.Name) + "), 0) + 1, false) FROM " + pgIdent(t.Name) + ";\n")
			}
		}
	}
	b.WriteString("COMMIT;\n")
	return b.String()
}

// sqliteRowsQuery makes SQLite itself print one Postgres INSERT per row.
func sqliteRowsQuery(t SqliteTable) string {
	names := make([]string, len(t.Columns))
	values := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		names[i] = c.Name
		q := pgIdent(c.Name)
		switch c.Type {
		case "boolean":
			values[i] = "CASE WHEN " + q + " IS NULL THEN 'NULL' WHEN " + q + " THEN 'TRUE' ELSE 'FALSE' END"
		case "bytea":
			values[i] = "CASE WHEN " + q + " IS NULL THEN 'NULL' ELSE '''\\x' || hex(" + q + ") || '''' END"
		case "text", "jsonb", "timestamp", "date":
			values[i] = "CASE WHEN " + q + " IS NULL THEN 'NULL' ELSE quote(CAST(" + q + " AS TEXT)) END"
		default:
			values[i] = "quote(" + q + ")"
		}
	}
	insert := "INSERT INTO " + pgIdent(t.Name) + " (" + identList(names) + ") VALUES ("
	return "SELECT " + sqliteLiteral(insert) + " || " + strings.Join(values, " || ',' || ") + " || ');' FROM " + pgIdent(t.Name)
}

// lazyExec opens its exec on first read, so only one table streams at a time.
type lazyExec struct {
	open func() (io.ReadCloser, error)
	rc   io.ReadCloser
}

func (l *lazyExec) Read(p []byte) (int, error) {
	if l.rc == nil {
		rc, err := l.open()
		if err != nil {
			return 0, err
		}
		l.rc = rc
	}
	n, err := l.rc.Read(p)
	if err != nil {
		_ = l.rc.Close()
	}
	return n, err
}

type failureReader struct {
	r   io.Reader
	err error
}

func (f *failureReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		f.err = err
	}
	return n, err
}

// Load copies the planned tables into the Postgres container in one transaction
// and checks row counts. COMMIT is only sent after every table streamed cleanly.
func (s *SqliteSource) Load(ctx context.Context, plan SqlitePlan, previous []string, target docker.Runtime, containerID string) (Verification, error) {
	if err := sqliteTargetFree(ctx, target, containerID, previous); err != nil {
		return Verification{}, err
	}
	parts := []io.Reader{strings.NewReader(SqliteSchemaSQL(plan, previous))}
	for _, t := range plan.Tables {
		query := sqliteRowsQuery(t)
		parts = append(parts, &lazyExec{open: func() (io.ReadCloser, error) {
			return s.runtime.Exec(ctx, s.id, []string{"sqlite3", "-readonly", "-noheader", sqliteSnapshot, query})
		}})
	}
	parts = append(parts, strings.NewReader(SqliteFinishSQL(plan)))
	in := &failureReader{r: io.MultiReader(parts...)}
	rc, err := target.ExecWithInput(ctx, containerID, sqlitePsql, in)
	if err != nil {
		return Verification{}, fmt.Errorf("datamigrate: load into postgres: %w", err)
	}
	defer func() { _ = rc.Close() }()
	_, err = io.Copy(io.Discard, rc)
	if in.err != nil {
		return Verification{}, fmt.Errorf("datamigrate: read sqlite rows: %w", in.err)
	}
	if err != nil {
		return Verification{}, fmt.Errorf("datamigrate: load into postgres: %w", err)
	}
	return sqliteVerify(ctx, plan, target, containerID)
}

func psqlRows(ctx context.Context, rt docker.Runtime, containerID, sql string) ([]string, error) {
	rc, err := rt.ExecWithInput(ctx, containerID, sqlitePsqlRows, strings.NewReader(sql))
	if err != nil {
		return nil, fmt.Errorf("datamigrate: query postgres: %w", err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("datamigrate: query postgres: %w", err)
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), nil
}

// sqliteTargetFree refuses a database holding tables this move did not create.
func sqliteTargetFree(ctx context.Context, rt docker.Runtime, containerID string, previous []string) error {
	lines, err := psqlRows(ctx, rt, containerID, "SELECT tablename FROM pg_tables WHERE schemaname = 'public';\n")
	if err != nil {
		return err
	}
	ours := map[string]bool{}
	for _, t := range previous {
		ours[t] = true
	}
	for _, l := range lines {
		if l != "" && !ours[l] {
			return fmt.Errorf("datamigrate: the target database already has a table %q: choose an empty database", l)
		}
	}
	return nil
}

func sqliteVerify(ctx context.Context, plan SqlitePlan, rt docker.Runtime, containerID string) (Verification, error) {
	var v Verification
	for _, t := range plan.Tables {
		lines, err := psqlRows(ctx, rt, containerID, "SELECT count(*) FROM "+pgIdent(t.Name)+";\n")
		if err != nil {
			return v, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(lines[0]), 10, 64)
		if err != nil {
			return v, fmt.Errorf("datamigrate: count %q: %w", t.Name, err)
		}
		tc := TableCount{Name: t.Name, Source: t.Rows, Target: n, OK: n == t.Rows}
		v.Checked++
		if !tc.OK {
			v.Mismatched++
		}
		v.Tables = append(v.Tables, tc)
	}
	return v, nil
}
