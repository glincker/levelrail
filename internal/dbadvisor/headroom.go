package dbadvisor

import (
	"context"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// txidLimit is the transaction id age at which Postgres can no longer tell old from new.
const txidLimit = 1 << 31

// TxidRow is one database's oldest unfrozen transaction id age.
type TxidRow struct {
	Database string `json:"name"`
	Age      int64  `json:"age"`
}

func txidSQL(th Thresholds) string {
	// ref: 4348bf76cfa4
	return `SELECT COALESCE(json_agg(t), '[]'::json) FROM (
SELECT datname::text AS name, age(datfrozenxid)::bigint AS age FROM pg_database WHERE datallowconn
ORDER BY 2 DESC LIMIT ` + itoa(int64(th.MaxFindings)) + `) t`
}

// headroomSeverity turns critical halfway between the warning threshold and full.
func headroomSeverity(pct float64, warnAt int) string {
	if pct >= float64(warnAt+100)/criticalFactor {
		return SeverityCritical
	}
	return SeverityWarn
}

// BuildTxidAge flags databases that used too much of the transaction id space.
func BuildTxidAge(rows []TxidRow, th Thresholds) []Finding {
	if th.TxidPercent <= 0 {
		return nil
	}
	var out []Finding
	for _, r := range rows {
		pct := float64(r.Age) * 100 / txidLimit
		if pct < float64(th.TxidPercent) {
			continue
		}
		name := CleanName(r.Database)
		out = append(out, Finding{
			ID: "txid_age:" + name, Kind: KindTxidAge, Severity: headroomSeverity(pct, th.TxidPercent),
			Title:      "Transaction ids are running out",
			Object:     name,
			Evidence:   map[string]any{"used_percent": round1(pct), "xid_age": r.Age, "warn_percent": th.TxidPercent},
			Suggestion: "Run VACUUM (FREEZE) on this database, and end long transactions and unused replication slots that hold freezing back. Postgres stops accepting writes before the ids run out.",
			Docs:       docsBase + "routine-vacuuming.html#VACUUM-FOR-WRAPAROUND",
		})
	}
	return out
}

// IDRow is one sequence or auto increment counter. Readable is false when the login may not see its value.
type IDRow struct {
	Schema   string  `json:"schema"`
	Table    string  `json:"tbl"`
	Column   string  `json:"col"`
	Sequence string  `json:"seq"`
	Last     float64 `json:"last"`
	Max      float64 `json:"max"`
	Readable bool    `json:"readable"`
}

// The limit is the smaller of the sequence's own maximum and what the column type holds.
func idHeadroomSQL(th Thresholds) string {
	return `SELECT COALESCE(json_agg(t), '[]'::json) FROM (
SELECT schema, tbl, col, seq, COALESCE(last, 0) AS last, max, readable FROM (
SELECT n.nspname::text AS schema, COALESCE(tc.relname::text, '') AS tbl, COALESCE(a.attname::text, '') AS col, c.relname::text AS seq,
  LEAST(q.seqmax, CASE a.atttypid WHEN 21 THEN 32767 WHEN 23 THEN 2147483647 ELSE q.seqmax END) AS max,
  has_sequence_privilege(c.oid, 'SELECT,USAGE') AS readable,
  CASE WHEN has_sequence_privilege(c.oid, 'SELECT,USAGE') THEN pg_sequence_last_value(c.oid) END AS last
FROM pg_sequence q JOIN pg_class c ON c.oid = q.seqrelid JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_depend d ON d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.refclassid = 'pg_class'::regclass AND d.deptype IN ('a', 'i') AND d.refobjsubid > 0
LEFT JOIN pg_class tc ON tc.oid = d.refobjid
LEFT JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid
WHERE q.seqincrement > 0 AND NOT q.seqcycle AND ` + systemFilter + `) s
WHERE NOT readable OR last * 100.0 >= max * ` + itoa(int64(th.IDUsedPercent)) + `
ORDER BY readable DESC, COALESCE(last, 0)::numeric / max DESC LIMIT ` + itoa(int64(th.MaxFindings)) + `) t`
}

// BuildIDHeadroom flags id columns and sequences close to their maximum, and says which could not be read.
func BuildIDHeadroom(rows []IDRow, th Thresholds) []Finding {
	if th.IDUsedPercent <= 0 {
		return nil
	}
	var out []Finding
	var hidden []string
	for _, r := range rows {
		object := plainName(r.Schema, r.Sequence)
		if r.Table != "" {
			object = plainName(r.Schema, r.Table) + "." + r.Column
		}
		if !r.Readable {
			hidden = append(hidden, object)
			continue
		}
		if r.Max <= 0 {
			continue
		}
		pct := r.Last * 100 / r.Max
		if pct < float64(th.IDUsedPercent) {
			continue
		}
		ev := map[string]any{"used_percent": round1(pct), "last_value": strconv.FormatFloat(r.Last, 'f', 0, 64), "max_value": strconv.FormatFloat(r.Max, 'f', 0, 64)}
		if r.Table != "" {
			ev["table"], ev["column"] = plainName(r.Schema, r.Table), r.Column
		}
		if r.Sequence != "" {
			ev["sequence"] = plainName(r.Schema, r.Sequence)
		}
		out = append(out, Finding{
			ID: "id_headroom:" + object, Kind: KindIDHeadroom, Severity: headroomSeverity(pct, th.IDUsedPercent),
			Title:      "Id values are running out",
			Object:     object,
			Evidence:   ev,
			Suggestion: "Change the column to a bigint type before it is full. Inserts fail once the maximum is reached, and the type change rewrites the table." + branchNote,
		})
	}
	if len(hidden) > 0 {
		f := notChecked("id headroom", "permission denied")
		f.Evidence["sequences"] = strings.Join(hidden[:min(len(hidden), 5)], ", ")
		f.Evidence["count"] = len(hidden)
		out = append(out, f)
	}
	return out
}

func notChecked(check, reason string) Finding {
	return Finding{ID: "not_checked:" + check, Kind: KindNotChecked, Severity: SeverityInfo,
		Title: "Not checked: " + check, Object: check, Evidence: map[string]any{"reason": reason}}
}

// failedCheck keeps a missing permission apart from a check that broke.
func failedCheck(check string, err error) Finding {
	reason := SafeReason(err)
	if reason == "permission denied" {
		return notChecked(check, reason)
	}
	return Finding{ID: "check_failed:" + check, Kind: KindCheckFailed, Severity: SeverityInfo,
		Title: "Check could not run: " + check, Object: check, Evidence: map[string]any{"reason": reason}}
}

func headroomFindings(ctx context.Context, t dbviewer.Target, th Thresholds) []Finding {
	var out []Finding
	var txids []TxidRow
	if err := queryRows(ctx, t, txidSQL(th), &txids); err != nil {
		out = append(out, failedCheck("transaction ids", err))
	} else {
		out = append(out, BuildTxidAge(txids, th)...)
	}
	var ids []IDRow
	if err := queryRows(ctx, t, idHeadroomSQL(th), &ids); err != nil {
		out = append(out, failedCheck("id headroom", err))
	} else {
		out = append(out, BuildIDHeadroom(ids, th)...)
	}
	return out
}
