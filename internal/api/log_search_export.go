package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/forms"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Same scope as the search: the export runs the same collection.
func init() {
	// ref: 9e1523a66b47
	tenantRoutes["GET /api/v1/logs/search/export"] = true
}

const (
	logExportCSV    = "csv"
	logExportNDJSON = "ndjson"
	logExportText   = "text"

	logExportTruncatedHeader = "X-Log-Export-Truncated"
	logExportRowsHeader      = "X-Log-Export-Rows"
	logExportSkippedHeader   = "X-Log-Export-Apps-Skipped"
)

var logExportCSVHeader = []string{"timestamp", "app", "source", "stream", "level", "message"}

type logExportLine struct {
	Timestamp time.Time `json:"timestamp"`
	App       string    `json:"app"`
	Source    string    `json:"source"`
	Stream    string    `json:"stream"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
}

// handleExportAllLogs writes the cross-app search as a file, newest lines
// first, cut at the row and byte caps.
func (rt *Router) handleExportAllLogs(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = logExportCSV
	}
	contentType, ext := "", ""
	switch format {
	case logExportCSV:
		contentType, ext = "text/csv; charset=utf-8", "csv"
	case logExportNDJSON:
		contentType, ext = "application/x-ndjson", "ndjson"
	case logExportText:
		contentType, ext = "text/plain; charset=utf-8", "txt"
	default:
		writeError(w, http.StatusBadRequest, "format must be one of csv, ndjson, text")
		return
	}
	caps := rt.runtimeSettings.LogSearchExportLimits(r.Context())
	found, ok := rt.collectAllLogs(w, r, "export logs", rt.runtimeSettings.LogSearchAllLimits(r.Context()), caps.MaxRows)
	if !ok {
		return
	}

	lines := make([]logExportLine, 0, len(found.hits))
	for _, h := range found.hits {
		e := toLogEntryResource(h.e)
		lines = append(lines, logExportLine{
			Timestamp: e.Timestamp.UTC(), App: h.app, Source: h.source, Stream: e.Stream, Level: e.Level,
			Message: telemetry.RedactLine(e.Message),
		})
	}
	body, rows, err := encodeLogExport(format, lines, caps.MaxBytes)
	if err != nil {
		rt.internalError(w, "api: export logs: encode", err)
		return
	}

	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "log-search-"+found.to.UTC().Format("20060102T150405Z")+"."+ext))
	h.Set(logExportRowsHeader, strconv.Itoa(rows))
	if found.truncated || rows < len(lines) {
		h.Set(logExportTruncatedHeader, "true")
	}
	if found.appsSkipped > 0 {
		h.Set(logExportSkippedHeader, strconv.Itoa(found.appsSkipped))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// encodeLogExport renders whole rows until the next one would pass maxBytes,
// and reports how many rows made it in.
func encodeLogExport(format string, lines []logExportLine, maxBytes int) ([]byte, int, error) {
	var out, row bytes.Buffer
	if format == logExportCSV {
		if err := writeCSVRecord(&out, logExportCSVHeader); err != nil {
			return nil, 0, err
		}
	}
	rows := 0
	for _, l := range lines {
		row.Reset()
		switch format {
		case logExportCSV:
			rec := []string{l.Timestamp.Format(time.RFC3339Nano), l.App, l.Source, l.Stream, l.Level, l.Message}
			for i := range rec {
				rec[i] = forms.CSVCell(rec[i])
			}
			if err := writeCSVRecord(&row, rec); err != nil {
				return nil, 0, err
			}
		case logExportNDJSON:
			if err := json.NewEncoder(&row).Encode(l); err != nil {
				return nil, 0, fmt.Errorf("encode ndjson line: %w", err)
			}
		default:
			// One line per entry, so a multi-line message cannot fake another app's row.
			msg := strings.NewReplacer("\r", " ", "\n", " ").Replace(l.Message)
			fmt.Fprintf(&row, "%s %s:%s %s %s\n", l.Timestamp.Format(time.RFC3339), l.Source, l.App, l.Stream, msg)
		}
		if out.Len()+row.Len() > maxBytes {
			break
		}
		out.Write(row.Bytes())
		rows++
	}
	return out.Bytes(), rows, nil
}

func writeCSVRecord(w io.Writer, rec []string) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(rec); err != nil {
		return fmt.Errorf("write csv record: %w", err)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("write csv record: %w", err)
	}
	return nil
}
