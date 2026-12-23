package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// ErrCanvasLayoutTooLarge means the merged layout passes the node or byte cap; nothing was written.
var ErrCanvasLayoutTooLarge = errors.New("store: canvas layout is too large")

// CanvasPoint is one card position on the Canvas.
type CanvasPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CanvasLayout is one user's saved card positions for one project and view.
type CanvasLayout struct {
	View      string
	Positions map[string]CanvasPoint
	UpdatedAt string
}

// CanvasLayoutMerge is one write: Set moves cards, Remove forgets them, Keep says which ids still exist for the caller.
type CanvasLayoutMerge struct {
	Set      map[string]CanvasPoint
	Remove   []string
	Keep     func(id string) bool
	MaxNodes int
	MaxBytes int
	Now      string
}

func roundCanvasCoord(v float64) float64 {
	// ref: 5e66772e5bdd
	return math.Round(v*10) / 10
}

// GetCanvasLayout returns the caller's own layout; found is false when none is saved.
func (db *DB) GetCanvasLayout(ctx context.Context, userID, projectID, view string) (CanvasLayout, bool, error) {
	return getCanvasLayout(ctx, db, userID, projectID, view)
}

type canvasLayoutQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getCanvasLayout(ctx context.Context, q canvasLayoutQueryer, userID, projectID, view string) (CanvasLayout, bool, error) {
	out := CanvasLayout{View: view, Positions: map[string]CanvasPoint{}}
	var raw string
	err := q.QueryRowContext(ctx, `SELECT positions, updated_at FROM canvas_layouts WHERE user_id = ? AND project_id = ? AND view = ?`,
		userID, projectID, view).Scan(&raw, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, fmt.Errorf("store: get canvas layout %q: %w", projectID, err)
	}
	// A row that no longer parses reads as empty, so the next save rewrites it rather than failing forever.
	if json.Unmarshal([]byte(raw), &out.Positions) != nil || out.Positions == nil {
		out.Positions = map[string]CanvasPoint{}
	}
	return out, true, nil
}

// MergeCanvasLayout applies one write over the stored layout in a transaction and prunes ids Keep rejects.
// An empty result deletes the row.
func (db *DB) MergeCanvasLayout(ctx context.Context, userID, projectID, view string, m CanvasLayoutMerge) (CanvasLayout, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return CanvasLayout{}, fmt.Errorf("store: merge canvas layout %q: %w", projectID, err)
	}
	defer func() { _ = tx.Rollback() }()
	cur, _, err := getCanvasLayout(ctx, tx, userID, projectID, view)
	if err != nil {
		return CanvasLayout{}, err
	}
	for _, id := range m.Remove {
		delete(cur.Positions, id)
	}
	for id, p := range m.Set {
		cur.Positions[id] = CanvasPoint{X: roundCanvasCoord(p.X), Y: roundCanvasCoord(p.Y)}
	}
	for id := range cur.Positions {
		if m.Keep != nil && !m.Keep(id) {
			delete(cur.Positions, id)
		}
	}
	if len(cur.Positions) > m.MaxNodes {
		return CanvasLayout{}, ErrCanvasLayoutTooLarge
	}
	cur.UpdatedAt = m.Now
	if len(cur.Positions) == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM canvas_layouts WHERE user_id = ? AND project_id = ? AND view = ?`, userID, projectID, view); err != nil {
			return CanvasLayout{}, fmt.Errorf("store: merge canvas layout %q: %w", projectID, err)
		}
		cur.UpdatedAt = ""
	} else {
		raw, err := json.Marshal(cur.Positions)
		if err != nil {
			return CanvasLayout{}, fmt.Errorf("store: encode canvas layout: %w", err)
		}
		if len(raw) > m.MaxBytes {
			return CanvasLayout{}, ErrCanvasLayoutTooLarge
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO canvas_layouts (user_id, project_id, view, positions, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id, project_id, view) DO UPDATE SET positions = excluded.positions, updated_at = excluded.updated_at`,
			userID, projectID, view, string(raw), m.Now); err != nil {
			return CanvasLayout{}, fmt.Errorf("store: save canvas layout %q: %w", projectID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return CanvasLayout{}, fmt.Errorf("store: merge canvas layout %q: %w", projectID, err)
	}
	return cur, nil
}

// DeleteCanvasLayout forgets the caller's layout for the view; a missing row is not an error.
func (db *DB) DeleteCanvasLayout(ctx context.Context, userID, projectID, view string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM canvas_layouts WHERE user_id = ? AND project_id = ? AND view = ?`, userID, projectID, view); err != nil {
		return fmt.Errorf("store: delete canvas layout %q: %w", projectID, err)
	}
	return nil
}
