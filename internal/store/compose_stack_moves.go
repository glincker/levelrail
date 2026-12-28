package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Stack move states. Only one move per stack is kept, the latest.
const (
	ComposeMoveRunning  = "running"
	ComposeMoveDone     = "done"
	ComposeMoveReverted = "reverted"
	ComposeMoveFailed   = "failed"
)

// ErrComposeMoveNotFound means the stack was never moved.
var ErrComposeMoveNotFound = errors.New("store: compose stack move not found")

// ComposeMoveMember is where one service was before the move.
type ComposeMoveMember struct {
	Name       string   `json:"name"`
	FromNodeID string   `json:"from_node_id"`
	Suspended  bool     `json:"suspended"`
	Volumes    []string `json:"volumes,omitempty"`
}

// ComposeMove is the durable record that lets an interrupted stack move be reverted.
type ComposeMove struct {
	AppID     string
	ToNodeID  string
	Status    string
	Phase     string
	Detail    string
	Members   []ComposeMoveMember
	UpdatedAt string
}

// SaveComposeMove replaces the stack's move record.
func (db *DB) SaveComposeMove(ctx context.Context, m ComposeMove) error {
	// ref: 28b73dfc6185
	members, err := json.Marshal(m.Members)
	if err != nil {
		return fmt.Errorf("save compose move: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO compose_stack_moves (app_id, to_node_id, status, phase, detail, members, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_id) DO UPDATE SET to_node_id = excluded.to_node_id, status = excluded.status, phase = excluded.phase, detail = excluded.detail, members = excluded.members, updated_at = excluded.updated_at`,
		m.AppID, m.ToNodeID, m.Status, m.Phase, m.Detail, string(members), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("save compose move: %w", err)
	}
	return nil
}

func scanComposeMove(scan func(...any) error) (ComposeMove, error) {
	var m ComposeMove
	var members string
	if err := scan(&m.AppID, &m.ToNodeID, &m.Status, &m.Phase, &m.Detail, &members, &m.UpdatedAt); err != nil {
		return ComposeMove{}, err
	}
	if err := json.Unmarshal([]byte(members), &m.Members); err != nil {
		return ComposeMove{}, fmt.Errorf("decode members: %w", err)
	}
	return m, nil
}

// GetComposeMove returns the stack's latest move.
func (db *DB) GetComposeMove(ctx context.Context, appID string) (ComposeMove, error) {
	m, err := scanComposeMove(db.QueryRowContext(ctx, `SELECT app_id, to_node_id, status, phase, detail, members, updated_at FROM compose_stack_moves WHERE app_id = ?`, appID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ComposeMove{}, ErrComposeMoveNotFound
	}
	if err != nil {
		return ComposeMove{}, fmt.Errorf("get compose move: %w", err)
	}
	return m, nil
}

// ListRunningComposeMoves returns the moves a restart interrupted.
func (db *DB) ListRunningComposeMoves(ctx context.Context) ([]ComposeMove, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_id, to_node_id, status, phase, detail, members, updated_at FROM compose_stack_moves WHERE status = ?`, ComposeMoveRunning)
	if err != nil {
		return nil, fmt.Errorf("list compose moves: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ComposeMove
	for rows.Next() {
		m, err := scanComposeMove(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("list compose moves: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list compose moves: %w", err)
	}
	return out, nil
}
