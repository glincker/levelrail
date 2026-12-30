package dbadvisor

import (
	"context"
	"strconv"

	"github.com/glincker/levelrail/internal/dbviewer"
)

const (
	mysqlDocs         = "https://dev.mysql.com/doc/refman/8.4/en/"
	mysqlSystemSchema = `('mysql','information_schema','performance_schema','sys')`
)

// cells returns a result's rows as strings, with NULL as "".
func cells(res dbviewer.Result, width int) [][]string {
	// ref: 789da5283dd8
	var out [][]string
	for _, row := range res.Rows {
		if len(row) != width {
			continue
		}
		r := make([]string, width)
		for i, c := range row {
			if c != nil {
				r[i] = *c
			}
		}
		out = append(out, r)
	}
	return out
}

func num(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func mysqlIDSQL(th Thresholds) string {
	return `SELECT s, t, c, nxt, mx FROM (
SELECT t.TABLE_SCHEMA AS s, t.TABLE_NAME AS t, c.COLUMN_NAME AS c, t.AUTO_INCREMENT AS nxt,
  CASE c.DATA_TYPE WHEN 'tinyint' THEN 127.5 WHEN 'smallint' THEN 32767.5 WHEN 'mediumint' THEN 8388607.5 WHEN 'int' THEN 2147483647.5 ELSE 9223372036854775807.5 END
    * IF(c.COLUMN_TYPE LIKE '%unsigned%', 2.0, 1.0) AS mx
FROM information_schema.TABLES t JOIN information_schema.COLUMNS c ON c.TABLE_SCHEMA = t.TABLE_SCHEMA AND c.TABLE_NAME = t.TABLE_NAME
WHERE c.EXTRA LIKE '%auto_increment%' AND t.AUTO_INCREMENT IS NOT NULL AND t.TABLE_SCHEMA NOT IN ` + mysqlSystemSchema + `) q
ORDER BY nxt / mx DESC LIMIT ` + itoa(int64(th.MaxFindings))
}

func mysqlSlowSQL(th Thresholds) string {
	return `SELECT DIGEST, COUNT_STAR, AVG_TIMER_WAIT / 1000000000, SUM_TIMER_WAIT / 1000000000, SUM_ROWS_SENT, LEFT(DIGEST_TEXT, 1024)
FROM performance_schema.events_statements_summary_by_digest
WHERE SCHEMA_NAME = DATABASE() AND DIGEST IS NOT NULL AND AVG_TIMER_WAIT >= ` + itoa(int64(th.SlowStatementMs)) + ` * 1000000000
ORDER BY SUM_TIMER_WAIT DESC LIMIT ` + itoa(int64(th.MaxFindings))
}

func mysqlUnusedSQL(th Thresholds) string {
	return `SELECT u.OBJECT_SCHEMA, u.OBJECT_NAME, u.INDEX_NAME FROM performance_schema.table_io_waits_summary_by_index_usage u
WHERE u.INDEX_NAME IS NOT NULL AND u.INDEX_NAME <> 'PRIMARY' AND u.COUNT_STAR = 0 AND u.OBJECT_SCHEMA NOT IN ` + mysqlSystemSchema + `
  AND EXISTS (SELECT 1 FROM information_schema.STATISTICS s WHERE s.TABLE_SCHEMA = u.OBJECT_SCHEMA AND s.TABLE_NAME = u.OBJECT_NAME AND s.INDEX_NAME = u.INDEX_NAME AND s.NON_UNIQUE = 1)
ORDER BY 1, 2, 3 LIMIT ` + itoa(int64(th.MaxFindings))
}

func mysqlFindings(ctx context.Context, t dbviewer.Target, th Thresholds) []Finding {
	var out []Finding
	query := func(check, sql string, width int) ([][]string, bool) {
		res, err := t.RunTrusted(ctx, sql)
		if err != nil {
			out = append(out, failedCheck(check, err))
			return nil, false
		}
		return cells(res, width), true
	}
	if rows, ok := query("id headroom", mysqlIDSQL(th), 5); ok {
		ids := make([]IDRow, 0, len(rows))
		for _, r := range rows {
			// AUTO_INCREMENT is the next value, and the limits carry a half so they survive float rounding.
			ids = append(ids, IDRow{Schema: r[0], Table: r[1], Column: r[2], Last: num(r[3]) - 1, Max: num(r[4]), Readable: true})
		}
		out = append(out, BuildIDHeadroom(ids, th)...)
	}
	rows, ok := query("performance schema", "SELECT @@performance_schema", 1)
	if !ok || len(rows) == 0 {
		return out
	}
	if rows[0][0] == "0" {
		return append(out, Finding{
			ID: "statements_not_enabled", Kind: KindStatementsOff, Severity: SeverityInfo,
			Title:      "performance_schema is off",
			Evidence:   map[string]any{"performance_schema": "off"},
			Suggestion: "Slow statements and unused indexes were not checked. Set performance_schema=ON under [mysqld] in the server configuration (or start it with --performance-schema=ON) and restart the database.",
			Docs:       mysqlDocs + "performance-schema-quick-start.html",
		})
	}
	if rows, ok := query("slow statements", mysqlSlowSQL(th), 6); ok {
		for _, r := range rows {
			sev := SeverityInfo
			if num(r[2]) >= float64(th.SlowStatementMs*criticalFactor) {
				sev = SeverityWarn
			}
			out = append(out, Finding{
				ID: "slow_statement:" + r[0], Kind: KindSlowStatement, Severity: sev,
				Title:  "Slow statement",
				Object: "digest " + r[0],
				Evidence: map[string]any{"calls": int64(num(r[1])), "mean_ms": round1(num(r[2])), "total_ms": round1(num(r[3])),
					"rows": int64(num(r[4])), "statement": CleanSQL(r[5], t.Dialect)},
				Suggestion: "Run EXPLAIN on this statement with realistic parameters and look for full table scans." + branchNote,
				Docs:       mysqlDocs + "using-explain.html",
			})
		}
	}
	if rows, ok := query("unused indexes", mysqlUnusedSQL(th), 3); ok {
		for _, r := range rows {
			object := plainName(r[0], r[2])
			out = append(out, Finding{
				ID: "unused_index:" + plainName(r[0], r[1]) + "." + r[2], Kind: KindUnusedIndex, Severity: SeverityWarn,
				Title:      "Index has not been used since the server started",
				Object:     object,
				Evidence:   map[string]any{"table": plainName(r[0], r[1])},
				Suggestion: "Check a full business cycle of uptime, then consider dropping this index." + branchNote,
				Docs:       mysqlDocs + "performance-schema-table-wait-summary-tables.html",
			})
		}
	}
	return out
}
