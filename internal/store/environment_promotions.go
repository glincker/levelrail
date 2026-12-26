package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrEnvironmentPromotionNotFound is returned when no promotion row matches.
var ErrEnvironmentPromotionNotFound = errors.New("store: environment promotion not found")

// PromotionApp is one app's change inside a promotion. The From side is what
// the target app ran before, so an undo can restore it.
type PromotionApp struct {
	App        string `json:"app"`
	SourceApp  string `json:"source_app,omitempty"`
	FromImage  string `json:"from_image"`
	FromDigest string `json:"from_digest,omitempty"`
	ToImage    string `json:"to_image"`
	ToDigest   string `json:"to_digest,omitempty"`
	Result     string `json:"result"`
	// Reason says why a failed or blocked app did not move.
	Reason string `json:"reason,omitempty"`
}

// EnvironmentPromotion is one recorded promotion (or undo of one) into an environment.
type EnvironmentPromotion struct {
	ID                string
	ProjectID         string
	FromEnvironmentID string
	ToEnvironmentID   string
	ActorType         string
	ActorID           string
	ActorName         string
	ApprovalID        string
	UndoOf            string
	UndoneBy          string
	UndoneAt          string
	Apps              []PromotionApp
	CreatedAt         string
}

// NewEnvironmentPromotionID mints a random promotion id.
func NewEnvironmentPromotionID() (string, error) {
	// ref: e8a0ccda0ff5
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate promotion id: %w", err)
	}
	return "prm_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

const environmentPromotionColumns = `id, project_id, from_environment_id, to_environment_id, actor_type, actor_id, actor_name,
	approval_id, undo_of, undone_by, undone_at, apps, created_at`

// SaveEnvironmentPromotion inserts a promotion row.
func (db *DB) SaveEnvironmentPromotion(ctx context.Context, p EnvironmentPromotion) error {
	apps, err := json.Marshal(append([]PromotionApp{}, p.Apps...))
	if err != nil {
		return fmt.Errorf("store: encode promotion apps: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO environment_promotions (`+environmentPromotionColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.ProjectID, p.FromEnvironmentID, p.ToEnvironmentID, p.ActorType, p.ActorID, p.ActorName,
		p.ApprovalID, p.UndoOf, p.UndoneBy, p.UndoneAt, string(apps), p.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: save environment promotion: %w", err)
	}
	return nil
}

func scanEnvironmentPromotion(scan func(...any) error) (EnvironmentPromotion, error) {
	var p EnvironmentPromotion
	var apps string
	if err := scan(&p.ID, &p.ProjectID, &p.FromEnvironmentID, &p.ToEnvironmentID, &p.ActorType, &p.ActorID, &p.ActorName,
		&p.ApprovalID, &p.UndoOf, &p.UndoneBy, &p.UndoneAt, &apps, &p.CreatedAt); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(apps), &p.Apps); err != nil {
		return p, fmt.Errorf("decode promotion apps: %w", err)
	}
	return p, nil
}

// GetEnvironmentPromotion returns one promotion or ErrEnvironmentPromotionNotFound.
func (db *DB) GetEnvironmentPromotion(ctx context.Context, id string) (EnvironmentPromotion, error) {
	p, err := scanEnvironmentPromotion(db.QueryRowContext(ctx, `SELECT `+environmentPromotionColumns+` FROM environment_promotions WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return EnvironmentPromotion{}, ErrEnvironmentPromotionNotFound
	}
	if err != nil {
		return EnvironmentPromotion{}, fmt.Errorf("store: get environment promotion: %w", err)
	}
	return p, nil
}

// ListEnvironmentPromotions returns one newest-first window of promotions into
// an environment plus the total row count.
func (db *DB) ListEnvironmentPromotions(ctx context.Context, environmentID string, limit, offset int) ([]EnvironmentPromotion, int, error) {
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM environment_promotions WHERE to_environment_id = ?`, environmentID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count environment promotions: %w", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT `+environmentPromotionColumns+` FROM environment_promotions WHERE to_environment_id = ?
		ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, environmentID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("store: list environment promotions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []EnvironmentPromotion
	for rows.Next() {
		p, err := scanEnvironmentPromotion(rows.Scan)
		if err != nil {
			return nil, 0, fmt.Errorf("store: scan environment promotion: %w", err)
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// MarkEnvironmentPromotionUndone claims a promotion for undo. It reports false
// when another undo already claimed it, so two callers never both restore.
func (db *DB) MarkEnvironmentPromotionUndone(ctx context.Context, id, by, at string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE environment_promotions SET undone_by = ?, undone_at = ? WHERE id = ? AND undone_by = ''`, by, at, id)
	if err != nil {
		return false, fmt.Errorf("store: mark environment promotion undone: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ReleaseEnvironmentPromotionUndone clears a claim whose undo restored nothing.
func (db *DB) ReleaseEnvironmentPromotionUndone(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE environment_promotions SET undone_by = '', undone_at = '' WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: release environment promotion claim: %w", err)
	}
	return nil
}
