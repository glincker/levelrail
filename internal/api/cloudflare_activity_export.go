package api

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	activityExportCSV    = "csv"
	activityExportNDJSON = "ndjson"
	// activityTruncatedCell is the first cell of the final CSV marker row.
	activityTruncatedCell = "# truncated"
	// activityExportFlushEvery keeps a long export moving to the client instead of sitting in a buffer.
	activityExportFlushEvery = 500
)

// activityCSVColumns is the export header, in column order.
var activityCSVColumns = []string{"id", "at", "by", "action", "target", "zone_id", "result"}

// csvSafeCell neutralizes spreadsheet formulas by prefixing a quote to cells that start like one.
func csvSafeCell(s string) string {
	// ref: 44974e07f716
	if s != "" && (strings.ContainsRune("=+-@\t\r", rune(s[0])) || s == activityTruncatedCell) {
		return "'" + s
	}
	return s
}

// activityExportRow is the NDJSON line; it carries the same fields as a CSV row.
type activityExportRow struct {
	ID     string `json:"id"`
	At     string `json:"at"`
	By     string `json:"by"`
	Action string `json:"action"`
	Target string `json:"target"`
	ZoneID string `json:"zone_id"`
	Result string `json:"result"`
}

// activityTruncatedLine is the final NDJSON marker line of a cut export.
type activityTruncatedLine struct {
	Truncated bool   `json:"truncated"`
	Reason    string `json:"reason"`
}

// handleExportCloudflareActivity streams the export. A cut stream ends with an in-band marker, as
// NDJSON {"truncated":true,"reason":"row_cap"|"scan_cap"} or a CSV row "# truncated",<reason>, and
// sets the X-Levelrail-Truncated trailer. A data cell equal to the marker text is quote-escaped.
func (rt *Router) handleExportCloudflareActivity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q, bad := parseCloudflareActivityQuery(r, rt.activityPageMax(ctx))
	if bad == "" && q.format == "" {
		q.format = activityExportCSV
	}
	if bad == "" && q.format != activityExportCSV && q.format != activityExportNDJSON {
		bad = "format must be csv or ndjson"
	}
	if bad != "" {
		writeCloudflareActivityError(w, http.StatusBadRequest, cloudflareActivityBadReq, bad)
		return
	}
	v, ok := rt.cloudflareActivityViewer(w, r)
	if !ok {
		return
	}
	if !v.showBy {
		q.by = ""
	}
	maxRows := rt.settingInt(ctx, runtimesettings.KeyCloudflareActivityExportMaxRows, 10000)
	h := w.Header()
	h.Set("Content-Disposition", `attachment; filename="cloudflare-activity.`+q.format+`"`)
	flusher, _ := w.(http.Flusher)
	var write func(it cloudflareActivityItem) error
	var mark func(reason string)
	finish := func() {}
	if q.format == activityExportNDJSON {
		h.Set("Content-Type", "application/x-ndjson; charset=utf-8")
		enc := json.NewEncoder(w)
		mark = func(reason string) { _ = enc.Encode(activityTruncatedLine{Truncated: true, Reason: reason}) }
		write = func(it cloudflareActivityItem) error {
			return enc.Encode(activityExportRow{ID: it.ID, At: it.At, By: it.By, Action: it.Action, Target: it.Target, ZoneID: it.ZoneID, Result: it.Result})
		}
	} else {
		h.Set("Content-Type", "text/csv; charset=utf-8")
		cw := csv.NewWriter(w)
		_ = cw.Write(activityCSVColumns)
		mark = func(reason string) { _ = cw.Write([]string{activityTruncatedCell, reason}) }
		write = func(it cloudflareActivityItem) error {
			row := []string{it.ID, it.At, it.By, it.Action, it.Target, it.ZoneID, it.Result}
			for j := range row {
				row[j] = csvSafeCell(row[j])
			}
			return cw.Write(row)
		}
		finish = cw.Flush
	}
	// Rows stream out as each keyset chunk is read, so memory stays flat. The truncation header is a
	// trailer because the cap is only known once the scan ends.
	h.Set("Trailer", "X-Levelrail-Truncated")
	written, failed, rowCapped := 0, false, false
	res, _ := rt.scanActivity(ctx, q, v, cloudflareActivityChunk, maxRows*cloudflareActivityScanFactor, func(it cloudflareActivityItem) bool {
		if written >= maxRows {
			rowCapped = true
			return false
		}
		if write(it) != nil {
			failed = true
			return false
		}
		written++
		if written%activityExportFlushEvery == 0 {
			finish()
			if flusher != nil {
				flusher.Flush()
			}
		}
		return true
	})
	if !failed && (rowCapped || res.capped) {
		reason := "scan_cap"
		if rowCapped {
			reason = "row_cap"
		}
		mark(reason)
		h.Set("X-Levelrail-Truncated", "true")
	}
	finish()
}
