package telemetry

import (
	"context"
	"fmt"
	"strings"
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// SearchDeployLogAttempts returns which of attemptIDs have a stored line containing query (ASCII case
// insensitive). The caller bounds attemptIDs and ctx, and must mask and re-match the lines itself.
func (db *DB) SearchDeployLogAttempts(ctx context.Context, attemptIDs []string, query string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(attemptIDs) == 0 || query == "" {
		return out, nil
	}
	args := make([]any, 0, len(attemptIDs)+1)
	for _, id := range attemptIDs {
		args = append(args, id)
	}
	args = append(args, "%"+likeEscaper.Replace(query)+"%")
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT attempt_id FROM deploy_logs WHERE attempt_id IN (?`+
		strings.Repeat(",?", len(attemptIDs)-1)+`) AND message LIKE ? ESCAPE '\'`, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: search deploy logs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("telemetry: scan deploy log match: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: iterate deploy log matches: %w", err)
	}
	return out, nil
}
