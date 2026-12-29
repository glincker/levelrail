package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Agent lifecycle states. Expiry is derived from ExpiresAt, never stored.
const (
	AgentStatusActive    = "active"
	AgentStatusSuspended = "suspended"
	AgentStatusRevoked   = "revoked"
)

// Agent is an AI agent principal owned by exactly one user.
type Agent struct {
	ID                   string
	OwnerUserID          string
	Name                 string
	ClientKind           string
	Description          string
	Status               string
	SuspendedBy          string
	Abilities            []string
	ProductionRequested  bool
	ProductionApprovedBy string
	ProductionApprovedAt *time.Time
	CreatedAt            time.Time
	ExpiresAt            time.Time
	LastActiveAt         *time.Time
	RevokedAt            *time.Time
	RevokedBy            string
}

// ErrAgentNotFound is returned when no agent (or token link) matches.
var ErrAgentNotFound = errors.New("store: agent not found")

const agentColumns = `a.id, a.owner_user_id, a.name, a.client_kind, a.description, a.status, a.suspended_by, a.abilities, a.production_requested, a.production_approved_by, a.production_approved_at, a.created_at, a.expires_at, a.last_active_at, a.revoked_at, a.revoked_by`

// SaveAgent inserts a new agent.
func (db *DB) SaveAgent(ctx context.Context, a Agent) error {
	// ref: 65e1ea20cbd0
	abilities, err := json.Marshal(nonNilSlice(a.Abilities))
	if err != nil {
		return fmt.Errorf("store: marshal agent abilities: %w", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO agents (id, owner_user_id, name, client_kind, description, status, abilities, production_requested, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.OwnerUserID, a.Name, a.ClientKind, a.Description, a.Status, string(abilities), a.ProductionRequested, formatTime(a.CreatedAt), formatTime(a.ExpiresAt))
	if err != nil {
		return fmt.Errorf("store: save agent %q: %w", a.ID, err)
	}
	return nil
}

func scanAgent(scan func(...any) error) (*Agent, error) {
	var a Agent
	var abilities, created, expires string
	var approvedAt, lastActive, revokedAt sql.NullString
	if err := scan(&a.ID, &a.OwnerUserID, &a.Name, &a.ClientKind, &a.Description, &a.Status, &a.SuspendedBy, &abilities, &a.ProductionRequested,
		&a.ProductionApprovedBy, &approvedAt, &created, &expires, &lastActive, &revokedAt, &a.RevokedBy); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(abilities), &a.Abilities); err != nil {
		return nil, fmt.Errorf("store: unmarshal agent abilities: %w", err)
	}
	var err error
	if a.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return nil, fmt.Errorf("store: parse agent created_at: %w", err)
	}
	if a.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
		return nil, fmt.Errorf("store: parse agent expires_at: %w", err)
	}
	for _, f := range []struct {
		src sql.NullString
		dst **time.Time
	}{{approvedAt, &a.ProductionApprovedAt}, {lastActive, &a.LastActiveAt}, {revokedAt, &a.RevokedAt}} {
		if !f.src.Valid || f.src.String == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, f.src.String)
		if err != nil {
			return nil, fmt.Errorf("store: parse agent time: %w", err)
		}
		*f.dst = &t
	}
	return &a, nil
}

// GetAgent returns one agent by id.
func (db *DB) GetAgent(ctx context.Context, id string) (*Agent, error) {
	a, err := scanAgent(db.QueryRowContext(ctx, `SELECT `+agentColumns+` FROM agents a WHERE a.id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get agent %q: %w", id, err)
	}
	return a, nil
}

// AgentForToken returns the agent a token is linked to, or ErrAgentNotFound
// for an unlinked token. A link whose agent row is missing is an error.
func (db *DB) AgentForToken(ctx context.Context, tokenID string) (*Agent, error) {
	var agentID string
	err := db.reader().QueryRowContext(ctx, `SELECT agent_id FROM agent_tokens WHERE token_id = ?`, tokenID).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get agent link: %w", err)
	}
	a, err := scanAgent(db.reader().QueryRowContext(ctx, `SELECT `+agentColumns+` FROM agents a WHERE a.id = ?`, agentID).Scan)
	if err != nil {
		return nil, fmt.Errorf("store: load linked agent %q: %w", agentID, err)
	}
	return a, nil
}

// ListAgents returns agents newest first; an empty owner lists all.
func (db *DB) ListAgents(ctx context.Context, ownerUserID string) ([]Agent, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+agentColumns+` FROM agents a WHERE (? = '' OR a.owner_user_id = ?) ORDER BY a.created_at DESC`, ownerUserID, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("store: list agents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Agent
	for rows.Next() {
		a, err := scanAgent(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan agent: %w", err)
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate agents: %w", err)
	}
	return out, nil
}

// LinkAgentToken records that tokenID belongs to agentID.
func (db *DB) LinkAgentToken(ctx context.Context, tokenID, agentID string) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO agent_tokens (token_id, agent_id) VALUES (?, ?)`, tokenID, agentID); err != nil {
		return fmt.Errorf("store: link agent token: %w", err)
	}
	return nil
}

// AgentTokenIDs maps every linked token id to its agent id.
func (db *DB) AgentTokenIDs(ctx context.Context) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT token_id, agent_id FROM agent_tokens`)
	if err != nil {
		return nil, fmt.Errorf("store: list agent tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var token, agent string
		if err := rows.Scan(&token, &agent); err != nil {
			return nil, fmt.Errorf("store: scan agent token: %w", err)
		}
		out[token] = agent
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate agent tokens: %w", err)
	}
	return out, nil
}

// SetAgentStatus suspends or revokes a non revoked agent; revocation is final. A suspension by
// someone other than the owner is never overwritten by a later one from the owner.
func (db *DB) SetAgentStatus(ctx context.Context, id, status, actor string) error {
	var revokedAt any
	revokedBy, suspendedBy := "", ""
	if status == AgentStatusRevoked {
		revokedAt, revokedBy = formatTime(time.Now()), actor
	}
	if status == AgentStatusSuspended {
		suspendedBy = actor
	}
	res, err := db.ExecContext(ctx, `
		UPDATE agents SET status = ?, revoked_at = ?, revoked_by = ?,
			suspended_by = CASE WHEN status = ? AND suspended_by != owner_user_id AND ? = owner_user_id THEN suspended_by ELSE ? END
		WHERE id = ? AND status != ?`,
		status, revokedAt, revokedBy, AgentStatusSuspended, suspendedBy, suspendedBy, id, AgentStatusRevoked)
	if err != nil {
		return fmt.Errorf("store: set agent status: %w", err)
	}
	return agentRowChanged(res, "set agent status")
}

// ResumeAgent reactivates a non revoked agent. Without byAdmin it only lifts the owner's own
// suspension, checked in the update so a concurrent admin suspension holds.
func (db *DB) ResumeAgent(ctx context.Context, id string, byAdmin bool) error {
	res, err := db.ExecContext(ctx, `
		UPDATE agents SET status = ?, suspended_by = ''
		WHERE id = ? AND status != ? AND (? OR status = ? OR suspended_by = owner_user_id)`,
		AgentStatusActive, id, AgentStatusRevoked, byAdmin, AgentStatusActive)
	if err != nil {
		return fmt.Errorf("store: resume agent: %w", err)
	}
	return agentRowChanged(res, "resume agent")
}

func agentRowChanged(res sql.Result, op string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s: rows affected: %w", op, err)
	}
	if n == 0 {
		return ErrAgentNotFound
	}
	return nil
}

// RevokeAllAgents revokes every agent that is not revoked yet.
func (db *DB) RevokeAllAgents(ctx context.Context, actor string) error {
	if err := db.execAndExpireApprovedSignIns(ctx, `UPDATE agents SET status = ?, revoked_at = ?, revoked_by = ? WHERE status != ?`,
		AgentStatusRevoked, formatTime(time.Now()), actor, AgentStatusRevoked); err != nil {
		return fmt.Errorf("store: revoke all agents: %w", err)
	}
	return nil
}

// SetAgentProductionApproval records (or, with an empty approver, removes) production reach.
func (db *DB) SetAgentProductionApproval(ctx context.Context, id, approver string) error {
	var at any
	if approver != "" {
		at = formatTime(time.Now())
	}
	if _, err := db.ExecContext(ctx, `UPDATE agents SET production_approved_by = ?, production_approved_at = ? WHERE id = ?`, approver, at, id); err != nil {
		return fmt.Errorf("store: set agent production approval: %w", err)
	}
	return nil
}

// TouchAgent records activity.
func (db *DB) TouchAgent(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `UPDATE agents SET last_active_at = ? WHERE id = ?`, formatTime(time.Now()), id); err != nil {
		return fmt.Errorf("store: touch agent: %w", err)
	}
	return nil
}
