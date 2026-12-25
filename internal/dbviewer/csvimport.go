package dbviewer

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Caps for one CSV import.
const (
	EnvCSVImportMaxBytes = "APP_DB_CSV_IMPORT_MAX_BYTES"
	EnvCSVImportMaxRows  = "APP_DB_CSV_IMPORT_MAX_ROWS"

	defaultCSVImportBytes = 5 << 20
	defaultCSVImportRows  = 10000
	csvSampleRows         = 5
	// csvMaxColumns is MySQL's own column limit, the highest of the supported engines.
	csvMaxColumns = 4096
)

// CSVImport is one file and how its columns map to the table.
type CSVImport struct {
	CSV string
	// Delimiter is a comma when empty.
	Delimiter string
	// NoHeader treats the first line as data; the file's columns are then named "1", "2" and so on.
	NoHeader bool
	// EmptyText keeps an empty cell as empty text instead of NULL.
	EmptyText bool
	// Columns maps a file column to a table column, "" skips it. Nil matches equal names.
	Columns map[string]string
}

// CSVImportPlan is a parsed file matched to a table, ready to run.
type CSVImportPlan struct {
	FileColumns []string
	// TableColumns are the columns a value can be written to.
	TableColumns []string
	Mapping      map[string]string
	Sample       [][]string
	Rows         int
	Fingerprint  string

	insert string
}

// CSVImportMaxBytesFromEnv is the largest CSV text one import accepts.
func CSVImportMaxBytesFromEnv(lookup func(string) (string, bool)) int {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	return envInt(lookup, EnvCSVImportMaxBytes, defaultCSVImportBytes)
}

func csvImportMaxRows() int { return envInt(os.LookupEnv, EnvCSVImportMaxRows, defaultCSVImportRows) }

func parseImportCSV(in CSVImport) (header []string, rows [][]string, err error) {
	text := strings.TrimPrefix(in.CSV, "\ufeff")
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, nil, fmt.Errorf("%w: the file is not UTF-8 text", ErrNotAllowed)
	}
	r := csv.NewReader(strings.NewReader(text))
	switch in.Delimiter {
	case "", ",":
	case ";", "\t", "|":
		r.Comma = rune(in.Delimiter[0])
	default:
		return nil, nil, fmt.Errorf("%w: the delimiter must be a comma, semicolon, tab or pipe", ErrNotAllowed)
	}
	maxRows := csvImportMaxRows()
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: the CSV cannot be read: %w", ErrNotAllowed, err)
		}
		if header == nil {
			if len(rec) > csvMaxColumns {
				return nil, nil, fmt.Errorf("%w: the file has more than %d columns", ErrNotAllowed, csvMaxColumns)
			}
			header = make([]string, len(rec))
			for i := range rec {
				if header[i] = strings.TrimSpace(rec[i]); in.NoHeader {
					header[i] = strconv.Itoa(i + 1)
				}
			}
			if !in.NoHeader {
				continue
			}
		}
		if len(rows) == maxRows {
			return nil, nil, fmt.Errorf("%w: the file has more than %d rows, split it into smaller files", ErrNotAllowed, maxRows)
		}
		rows = append(rows, rec)
	}
	seen := map[string]bool{}
	for _, h := range header {
		if h == "" || seen[h] {
			return nil, nil, fmt.Errorf("%w: every column in the first line needs its own name", ErrNotAllowed)
		}
		seen[h] = true
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("%w: the file has no rows", ErrNotAllowed)
	}
	return header, rows, nil
}

// mapColumns returns the mapping to use and, per file column, the table column it fills ("" skips it).
func (m editTable) mapColumns(header []string, asked map[string]string) (map[string]string, []string, error) {
	if len(asked) > len(header) {
		return nil, nil, fmt.Errorf("%w: more columns are matched than the file has", ErrNotAllowed)
	}
	mapping, targets := make(map[string]string, len(header)), make([]string, len(header))
	for from := range asked {
		if !slices.Contains(header, from) {
			return nil, nil, fmt.Errorf("%w: the file has no column %q", ErrNotAllowed, from)
		}
	}
	used := map[string]bool{}
	for i, h := range header {
		to := asked[h]
		if asked == nil {
			for _, c := range m.cols {
				if c.writable() && !used[c.name] && (c.name == h || to == "" && strings.EqualFold(c.name, h)) {
					to = c.name
				}
			}
		}
		mapping[h], targets[i] = to, to
		if to == "" {
			continue
		}
		col, ok := m.column(to)
		switch {
		case !ok:
			return nil, nil, fmt.Errorf("%w: the table has no column %q", ErrNotAllowed, to)
		case !col.writable():
			return nil, nil, fmt.Errorf("%w: column %q is generated or binary and cannot be set here", ErrNotAllowed, to)
		case used[to]:
			return nil, nil, fmt.Errorf("%w: two file columns fill column %q", ErrNotAllowed, to)
		}
		used[to] = true
	}
	return mapping, targets, nil
}

func (c editColumn) writable() bool { return !c.generated && !c.binary }

// PlanCSVImport parses the file and matches it to the table. It changes nothing. A plan whose
// mapping fills no column can be shown, but not applied.
func (t Target) PlanCSVImport(ctx context.Context, schema, table string, in CSVImport) (CSVImportPlan, error) {
	if t.Dialect != DialectPostgres && t.Dialect != DialectMySQL && t.Dialect != DialectMariaDB {
		return CSVImportPlan{}, fmt.Errorf("%w: a CSV file cannot be imported on this engine", ErrNotAllowed)
	}
	if !validIdent(schema) || !validIdent(table) {
		return CSVImportPlan{}, ErrNotFound
	}
	if systemSchema(schema) {
		return CSVImportPlan{}, fmt.Errorf("%w: system tables cannot be edited", ErrNotAllowed)
	}
	header, rows, err := parseImportCSV(in)
	if err != nil {
		return CSVImportPlan{}, err
	}
	meta, err := t.insertTable(ctx, schema, table)
	if err != nil {
		return CSVImportPlan{}, err
	}
	mapping, targets, err := meta.mapColumns(header, in.Columns)
	if err != nil {
		return CSVImportPlan{}, err
	}
	p := CSVImportPlan{FileColumns: header, Mapping: mapping, Rows: len(rows), Sample: rows[:min(len(rows), csvSampleRows)]}
	for _, c := range meta.cols {
		if c.writable() {
			p.TableColumns = append(p.TableColumns, c.name)
		}
	}
	name := t.quoteIdent(schema) + "." + t.quoteIdent(table)
	p.insert = t.csvInsertSQL(name, meta, targets, rows, in.EmptyText)
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q", name, targets))
	p.Fingerprint = hex.EncodeToString(sum[:])[:16]
	return p, nil
}

// csvInsertSQL is one statement for all rows, so a row number in the database's error is the file's row.
func (t Target) csvInsertSQL(table string, meta editTable, targets []string, rows [][]string, emptyText bool) string {
	var cols []string
	overriding := ""
	for _, name := range targets {
		if name == "" {
			continue
		}
		cols = append(cols, t.quoteIdent(name))
		if c, _ := meta.column(name); c.identityAlways {
			overriding = " OVERRIDING SYSTEM VALUE"
		}
	}
	if len(cols) == 0 {
		return ""
	}
	var s strings.Builder
	s.WriteString("INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ")" + overriding + " VALUES\n")
	for i, row := range rows {
		if i > 0 {
			s.WriteString(",\n")
		}
		sep := "("
		for j, name := range targets {
			if name == "" {
				continue
			}
			v := &row[j]
			if *v == "" && !emptyText {
				v = nil
			}
			s.WriteString(sep + t.editLiteral(v))
			sep = ", "
		}
		s.WriteString(")")
	}
	return s.String()
}

// ApplyCSVImport inserts every row in one transaction and returns how many the database kept,
// or -1 when they were stored but the count could not be read.
func (t Target) ApplyCSVImport(ctx context.Context, p CSVImportPlan) (int, error) {
	if p.insert == "" {
		return 0, fmt.Errorf("%w: match at least one file column to a table column", ErrNotAllowed)
	}
	t.Limits = trustedLimits(t.Limits)
	// Without the COMMIT a script that is cut short leaves nothing behind.
	res, rowsLost, err := t.runWriteScript(ctx, func(sentinel string) string {
		if t.Dialect == DialectPostgres {
			quiet := ""
			if !t.External {
				quiet = postgresQuietLog
			}
			return quiet + "\\pset null '" + sentinel + "'\nSET client_encoding TO 'UTF8';\nBEGIN;\n" +
				"WITH lr_in AS (" + p.insert + "\nRETURNING 1) SELECT pg_catalog.count(*) AS inserted FROM lr_in;\nCOMMIT;\n"
		}
		return t.mysqlWritePrelude() + p.insert + ";\nSELECT ROW_COUNT() AS inserted;\nCOMMIT;\n"
	})
	if err != nil {
		return 0, err
	}
	if !rowsLost && len(res.Rows) == 0 {
		// The count comes before the COMMIT, so without it the script may not have got that far.
		return 0, fmt.Errorf("%w: the database client returned no result", ErrOutcomeUnknown)
	}
	if rowsLost || len(res.Rows) != 1 {
		return -1, nil
	}
	n, err := strconv.Atoi(cell(res.Rows[0], 0))
	if err != nil {
		return -1, nil //nolint:nilerr // the rows are in, only their count is unknown
	}
	return n, nil
}
