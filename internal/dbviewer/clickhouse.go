package dbviewer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// DialectClickHouse is browse and query only: no statement ever runs writable.
const DialectClickHouse Dialect = "clickhouse"

var errClickHouseReadOnly = fmt.Errorf("%w: the ClickHouse explorer is read only", ErrNotAllowed)

// errClickHouseReader is the whole fallback: reads never run as the admin.
var errClickHouseReader = fmt.Errorf("%w: the read-only ClickHouse explorer user is not ready; it is created on the next reconcile pass of a running database and needs the secrets master key", ErrNotAllowed)

// clickhouseCmd logs in as ExplorerRole, whose grants and readonly profile the
// server enforces. Some versions reset a limit with "= DEFAULT", so the guard refuses SETTINGS.
func clickhouseCmd(lim Limits) []string {
	// ref: e48cd3ff2c52
	flags := []string{"--format=JSONCompactEachRowWithNames"}
	for _, l := range clickhouseLimits(lim) {
		flags = append(flags, "--"+l.name+"="+l.value)
	}
	return []string{"sh", "-c", clickhouseReaderLogin + `exec clickhouse-client --user ` + ExplorerRole +
		` --database="${CLICKHOUSE_DB:-default}" ` + strings.Join(flags, " ")}
}

type clickhouseLimit struct {
	name, value string
	// fixed values may not change at all; the rest are ceilings that cannot reach 0 (unlimited).
	fixed bool
}

// clickhouseLimits is the one list behind both the query flags and the user's constraints.
func clickhouseLimits(lim Limits) []clickhouseLimit {
	seconds := max(1, int(math.Ceil(lim.Timeout.Seconds())))
	return []clickhouseLimit{
		{name: "max_execution_time", value: strconv.Itoa(seconds)},
		{name: "timeout_overflow_mode", value: "throw", fixed: true},
		{name: "max_result_rows", value: strconv.Itoa(lim.MaxRows + 1)},
		{name: "max_result_bytes", value: strconv.Itoa(lim.MaxBytes)},
		{name: "result_overflow_mode", value: "break", fixed: true},
		{name: "max_memory_usage", value: strconv.Itoa(lim.MaxMemoryBytes)},
	}
}

// parseJSONRows reads one JSON array per line, the first holding the names.
func parseJSONRows(r io.Reader, lim Limits) (Result, error) {
	capped := &capReader{r: r, left: lim.MaxBytes}
	dec := json.NewDecoder(capped)
	res := Result{Columns: []string{}, Rows: [][]*string{}}
	header := false
	for {
		var rec []json.RawMessage
		if err := dec.Decode(&rec); err != nil {
			if capped.tripd {
				res.Truncated = true
				break
			}
			if errors.Is(err, io.EOF) {
				break
			}
			return res, err
		}
		if !header {
			header = true
			for _, v := range rec {
				name := jsonCell(v, lim.MaxCellBytes)
				if name == nil {
					return res, errors.New("dbviewer: unreadable column name")
				}
				res.Columns = append(res.Columns, *name)
			}
			continue
		}
		if len(res.Rows) >= lim.MaxRows {
			res.Truncated = true
			break
		}
		row := make([]*string, len(rec))
		for i, v := range rec {
			row[i] = jsonCell(v, lim.MaxCellBytes)
		}
		res.Rows = append(res.Rows, row)
	}
	res.RowCount = len(res.Rows)
	return res, nil
}

func jsonCell(v json.RawMessage, limit int) *string {
	s := string(v)
	if s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var decoded string
		if err := json.Unmarshal(v, &decoded); err == nil {
			s = decoded
		}
	}
	s = truncateCell(s, limit)
	return &s
}

const clickhouseSystemFilter = `database NOT IN ('system','information_schema','INFORMATION_SCHEMA')`

// The column order below matches what assembleMySQL reads.
const (
	clickhouseTablesSQL  = `SELECT database, name, if(engine LIKE '%View', 'VIEW', 'BASE TABLE'), ifNull(total_rows, 0), ifNull(total_bytes, 0) FROM system.tables WHERE is_temporary = 0 AND ` + clickhouseSystemFilter
	clickhouseColumnsSQL = `SELECT database, table, name, type, if(startsWith(type, 'Nullable('), 'YES', 'NO'), default_expression, if(is_in_primary_key, 'PRI', '') FROM system.columns WHERE ` + clickhouseSystemFilter
	clickhouseIndexSQL   = `SELECT database, table, name, '1', expr FROM system.data_skipping_indices WHERE ` + clickhouseSystemFilter
)

func (t Target) clickhouseSchema(ctx context.Context, outline bool) ([]SchemaNode, error) {
	lim := strconv.Itoa(t.Limits.SchemaRows)
	tables, err := t.RunTrusted(ctx, clickhouseTablesSQL+` ORDER BY database, name LIMIT `+lim)
	if err != nil {
		return nil, err
	}
	if outline {
		return assembleMySQL(tables, Result{}, Result{}), nil
	}
	cols, err := t.RunTrusted(ctx, clickhouseColumnsSQL+` ORDER BY database, table, position LIMIT `+strconv.Itoa(t.Limits.SchemaRows*20))
	if err != nil {
		return nil, err
	}
	idx, err := t.RunTrusted(ctx, clickhouseIndexSQL+` ORDER BY database, table, name LIMIT `+lim)
	if err != nil {
		return nil, err
	}
	return assembleMySQL(tables, cols, idx), nil
}

func (t Target) clickhouseStructure(ctx context.Context, schema, table string) (Structure, error) {
	s, n := quoteLiteral(schema), quoteLiteral(table)
	meta, err := t.RunTrusted(ctx, clickhouseTablesSQL+` AND database = `+s+` AND name = `+n)
	if err != nil {
		return Structure{}, err
	}
	cols, err := t.RunTrusted(ctx, clickhouseColumnsSQL+` AND database = `+s+` AND table = `+n+` ORDER BY position`)
	if err != nil {
		return Structure{}, err
	}
	idx, err := t.RunTrusted(ctx, clickhouseIndexSQL+` AND database = `+s+` AND table = `+n+` ORDER BY name`)
	if err != nil {
		return Structure{}, err
	}
	nodes := assembleMySQL(meta, cols, idx)
	if len(nodes) == 0 || len(nodes[0].Tables) == 0 {
		return Structure{}, ErrNotFound
	}
	tb := nodes[0].Tables[0]
	out := Structure{
		Schema: schema, Name: table, Kind: tb.Kind, RowEstimate: tb.RowEstimate, SizeBytes: tb.SizeBytes,
		Columns: tb.Columns, Indexes: tb.Indexes, ForeignKeys: []ForeignKey{}, ReferencedBy: []ForeignKey{},
	}
	ddl, err := t.RunTrusted(ctx, "SHOW CREATE TABLE "+t.quoteIdent(schema)+"."+t.quoteIdent(table))
	if err == nil && len(ddl.Rows) > 0 {
		out.DDL = cell(ddl.Rows[0], 0)
	}
	return out, nil
}
