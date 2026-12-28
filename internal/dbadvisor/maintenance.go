package dbadvisor

import (
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Maintenance actions. No other statement can be run through this path.
const (
	MaintainVacuumAnalyze = "vacuum_analyze"
	MaintainAnalyze       = "analyze"
	MaintainVacuumFull    = "vacuum_full"
	MaintainReindex       = "reindex"
)

// ErrMaintenance marks a request outside the fixed action list.
var ErrMaintenance = errors.New("unsupported maintenance action")

var maintenanceVerbs = map[string]string{
	MaintainVacuumAnalyze: "VACUUM (ANALYZE) ",
	MaintainAnalyze:       "ANALYZE ",
	MaintainVacuumFull:    "VACUUM (FULL, ANALYZE) ",
	MaintainReindex:       "REINDEX TABLE CONCURRENTLY ",
}

// MaintenanceNeedsConfirm is true for actions that lock the table against reads and writes.
func MaintenanceNeedsConfirm(action string) bool { return action == MaintainVacuumFull }

// MaintenanceScript builds the statement for one table, tagged so it can be found and cancelled.
func MaintenanceScript(action, schema, table, tag string) (string, error) {
	// ref: 33849da0ed5c
	verb, ok := maintenanceVerbs[action]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrMaintenance, action)
	}
	if schema == "" || table == "" || strings.ContainsRune(schema+table, 0) {
		return "", fmt.Errorf("%w: a schema and a table are required", ErrMaintenance)
	}
	return "SET application_name = " + quoteText(tag) + ";\n" + verb + qualified(schema, table) + ";\n", nil
}

func quoteText(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// MaintenanceCancelScript cancels the run carrying tag.
func MaintenanceCancelScript(tag string) string {
	return "SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE application_name = " + quoteText(tag) + ";\n"
}

// MaintenanceProgressScript reads the blocks done and total of the run carrying tag.
func MaintenanceProgressScript(tag string) string {
	where := " p JOIN pg_stat_activity a USING (pid) WHERE a.application_name = " + quoteText(tag)
	return "SELECT p.heap_blks_scanned, p.heap_blks_total FROM pg_stat_progress_vacuum" + where +
		" UNION ALL SELECT p.sample_blks_scanned, p.sample_blks_total FROM pg_stat_progress_analyze" + where +
		" UNION ALL SELECT p.blocks_done, p.blocks_total FROM pg_stat_progress_create_index" + where + ";\n"
}

// ParseProgress returns a percentage, false when the server reports none.
func ParseProgress(out string) (int, bool) {
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return 0, false
	}
	for _, r := range rows {
		if len(r) != 2 {
			continue
		}
		done, derr := strconv.ParseInt(r[0], 10, 64)
		total, terr := strconv.ParseInt(r[1], 10, 64)
		if derr == nil && terr == nil && total > 0 {
			return int(min(done*100/total, 100)), true
		}
	}
	return 0, false
}
