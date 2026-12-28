package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/forms"
)

var accessExportCSVHeader = []string{"time", "app", "host", "method", "path", "status", "duration_ms", "bytes_in", "bytes_out", "request_id", "trace_id"}

// writeAccessExport renders a search page as a file. It carries the fields of the JSON route and no others.
func (rt *Router) writeAccessExport(w http.ResponseWriter, format string, res accessSearchResponse) {
	// ref: f80fb0c7d624
	body, err := encodeAccessExport(format, res.Records)
	if err != nil {
		rt.internalError(w, "api: access search: encode export", err)
		return
	}
	contentType := "text/csv; charset=utf-8"
	if format == logExportNDJSON {
		contentType = "application/x-ndjson"
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "requests-"+res.To.UTC().Format("20060102T150405Z")+"."+format))
	h.Set(logExportRowsHeader, strconv.Itoa(len(res.Records)))
	if res.Truncated || res.NextCursor != "" {
		h.Set(logExportTruncatedHeader, "true")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func encodeAccessExport(format string, rows []accessSearchRow) ([]byte, error) {
	var out bytes.Buffer
	if format == logExportNDJSON {
		enc := json.NewEncoder(&out)
		for _, row := range rows {
			if err := enc.Encode(row); err != nil {
				return nil, fmt.Errorf("encode ndjson line: %w", err)
			}
		}
		return out.Bytes(), nil
	}
	if err := writeCSVRecord(&out, accessExportCSVHeader); err != nil {
		return nil, err
	}
	for _, r := range rows {
		rec := []string{
			r.Time.UTC().Format(time.RFC3339Nano), r.App, r.Host, r.Method, r.Path, strconv.Itoa(r.Status),
			strconv.FormatFloat(r.Millis, 'f', -1, 64), strconv.FormatInt(r.BytesIn, 10), strconv.FormatInt(r.BytesOut, 10), r.RequestID, r.TraceID,
		}
		// Host and path come from the client, so a cell must not start a formula.
		for i := range rec {
			rec[i] = forms.CSVCell(rec[i])
		}
		if err := writeCSVRecord(&out, rec); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}
