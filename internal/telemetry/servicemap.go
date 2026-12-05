package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// CallSpan is one inbound span joined to the outbound span that parents it.
// ParentResourceID is empty when no readable outbound parent is stored.
type CallSpan struct {
	TraceID          string
	ParentID         string
	ResourceID       string
	StatusCode       int
	ParentResourceID string
	ParentStatusCode int
	ParentStartNs    int64
	ParentEndNs      int64
}

// ListCallSpans reads the newest limit server or consumer spans of the given
// resources in [from, to). Parents are matched within the same resources only,
// so nothing outside the list is read or counted. truncated reports a hit cap.
func (db *DB) ListCallSpans(ctx context.Context, resourceIDs []string, from, to time.Time, limit int) (out []CallSpan, truncated bool, err error) {
	// ref: eb175f77dd5c
	if len(resourceIDs) == 0 || limit <= 0 {
		return nil, false, nil
	}
	ids, err := json.Marshal(resourceIDs)
	if err != nil {
		return nil, false, fmt.Errorf("telemetry: call span ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		WITH c AS (
			SELECT trace_id, parent_id, resource_id, status_code, start_ns FROM spans
			WHERE resource_id IN (SELECT value FROM json_each(?1))
			  AND start_ns >= ?2 AND start_ns < ?3 AND kind IN (2, 5) AND parent_id <> ''
			ORDER BY start_ns DESC LIMIT ?4)
		SELECT c.trace_id, c.parent_id, c.resource_id, c.status_code,
		       p.resource_id, p.status_code, p.start_ns, p.end_ns
		FROM c LEFT JOIN spans p
		  ON p.trace_id = c.trace_id AND p.span_id = c.parent_id AND p.kind IN (3, 4)
		 AND p.resource_id IN (SELECT value FROM json_each(?1))
		ORDER BY c.start_ns DESC`, string(ids), from.UnixNano(), to.UnixNano(), limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("telemetry: list call spans: %w", err)
	}
	defer func() { _ = rows.Close() }()
	read := 0
	for rows.Next() {
		var s CallSpan
		var res sql.NullString
		var status, start, end sql.NullInt64
		if err := rows.Scan(&s.TraceID, &s.ParentID, &s.ResourceID, &s.StatusCode, &res, &status, &start, &end); err != nil {
			return nil, false, fmt.Errorf("telemetry: scan call span: %w", err)
		}
		if read++; read > limit {
			truncated = true
			break
		}
		s.ParentResourceID, s.ParentStatusCode = res.String, int(status.Int64)
		s.ParentStartNs, s.ParentEndNs = start.Int64, end.Int64
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("telemetry: list call spans: %w", err)
	}
	return out, truncated, nil
}
