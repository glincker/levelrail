package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Agent sign-in request states. Lapsing is derived from ExpiresAt.
const (
	AgentSignInPending  = "pending"
	AgentSignInApproved = "approved"
	AgentSignInDenied   = "denied"
	AgentSignInExpired  = "expired"
	AgentSignInRedeemed = "redeemed"
)

// AgentSignInRequest is an AI agent waiting for a human to approve it. Only code hashes are kept.
type AgentSignInRequest struct {
	ID                 string
	DeviceCodeHash     string
	UserCodeHash       string
	BindingHash        string
	Channel            string
	Name               string
	ClientKind         string
	Description        string
	RequestedAbilities []string
	IP                 string
	// IPKey is what the per-address limits count; empty means IP.
	IPKey            string
	UserAgent        string
	Status           string
	FailedLookups    int
	LastPollAt       time.Time
	PollInterval     time.Duration
	DecidedBy        string
	DecidedAt        time.Time
	GrantedAbilities []string
	LifetimeDays     int
	AgentID          string
	CreatedAt        time.Time
	ExpiresAt        time.Time
}

// AgentSignInLimits bounds unauthenticated request creation; both are enforced inside the insert.
type AgentSignInLimits struct {
	PendingMax int
	PerIPMax   int
	PerIPSpan  time.Duration
	// PerIPPendingMax 0 leaves only the global pending cap.
	PerIPPendingMax int
}

// AgentSignInDecision is a human's verdict on a pending request.
type AgentSignInDecision struct {
	Approve          bool
	DecidedBy        string
	GrantedAbilities []string
	LifetimeDays     int
}

var (
	// ErrAgentSignInNotFound is returned when no request matches.
	ErrAgentSignInNotFound = errors.New("store: agent sign-in request not found")
	// ErrAgentSignInState is returned when a request is no longer in the state a change needs.
	ErrAgentSignInState = errors.New("store: agent sign-in request is not open for this change")
	// ErrAgentSignInPendingFull is returned when too many requests already wait.
	ErrAgentSignInPendingFull = errors.New("store: too many pending agent sign-in requests")
	// ErrAgentSignInIPPendingFull is returned when too many requests from one address already wait.
	ErrAgentSignInIPPendingFull = errors.New("store: too many pending agent sign-in requests from this address")
	// ErrAgentSignInIPLimit is returned when one address started too many requests.
	ErrAgentSignInIPLimit = errors.New("store: too many agent sign-in requests from this address")
)

const agentSignInColumns = `id, device_code_hash, user_code_hash, binding_hash, channel, name, client_kind, description, requested_abilities, ip, user_agent, status, failed_lookups, last_poll_at, poll_interval, decided_by, decided_at, granted_abilities, lifetime_days, agent_id, created_at, expires_at`

// CreateAgentSignInRequest stores a new pending request, pruning lapsed rows that no longer count toward a limit.
func (db *DB) CreateAgentSignInRequest(ctx context.Context, req AgentSignInRequest, lim AgentSignInLimits) error {
	// ref: af1114a84e17
	now := req.CreatedAt.UnixMilli()
	since := req.CreatedAt.Add(-lim.PerIPSpan).UnixMilli()
	if _, err := db.ExecContext(ctx, `DELETE FROM agent_sign_in_requests WHERE expires_at <= ? AND created_at <= ?`, now, since); err != nil {
		return fmt.Errorf("store: prune agent sign-in requests: %w", err)
	}
	abilities, err := json.Marshal(nonNilSlice(req.RequestedAbilities))
	if err != nil {
		return fmt.Errorf("store: marshal requested abilities: %w", err)
	}
	if req.IPKey == "" {
		req.IPKey = req.IP
	}
	perIPPending := lim.PerIPPendingMax
	if perIPPending <= 0 {
		perIPPending = lim.PendingMax
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO agent_sign_in_requests (id, device_code_hash, user_code_hash, binding_hash, channel, name, client_kind, description, requested_abilities, ip, ip_key, user_agent, status, poll_interval, created_at, expires_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM agent_sign_in_requests WHERE status = ? AND expires_at > ?) < ?
		  AND (SELECT COUNT(*) FROM agent_sign_in_requests WHERE ip_key = ? AND status = ? AND expires_at > ?) < ?
		  AND (SELECT COUNT(*) FROM agent_sign_in_requests WHERE ip_key = ? AND created_at > ?) < ?`,
		req.ID, req.DeviceCodeHash, req.UserCodeHash, req.BindingHash, req.Channel, req.Name, req.ClientKind, req.Description, string(abilities),
		req.IP, req.IPKey, req.UserAgent, AgentSignInPending, int64(req.PollInterval/time.Second), now, req.ExpiresAt.UnixMilli(),
		AgentSignInPending, now, lim.PendingMax, req.IPKey, AgentSignInPending, now, perIPPending, req.IPKey, since, lim.PerIPMax)
	if err != nil {
		return fmt.Errorf("store: create agent sign-in request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: create agent sign-in request: %w", err)
	}
	if n == 1 {
		return nil
	}
	return db.agentSignInRefusal(ctx, req.IPKey, now, since, perIPPending, lim.PerIPMax)
}

// agentSignInRefusal names which limit stopped an insert.
func (db *DB) agentSignInRefusal(ctx context.Context, ipKey string, now, since int64, perIPPending, perIPMax int) error {
	var started, waiting int
	err := db.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN created_at > ? THEN 1 END), COUNT(CASE WHEN status = ? AND expires_at > ? THEN 1 END) FROM agent_sign_in_requests WHERE ip_key = ?`,
		since, AgentSignInPending, now, ipKey).Scan(&started, &waiting)
	switch {
	case err != nil:
		return fmt.Errorf("store: count agent sign-in requests: %w", err)
	case started >= perIPMax:
		return ErrAgentSignInIPLimit
	case waiting >= perIPPending:
		return ErrAgentSignInIPPendingFull
	}
	return ErrAgentSignInPendingFull
}

// expireApprovedAgentSignIns ends approvals not picked up yet, so a lock or revoke all outlives them.
func expireApprovedAgentSignIns(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE agent_sign_in_requests SET status = ? WHERE status = ?`, AgentSignInExpired, AgentSignInApproved); err != nil {
		return fmt.Errorf("store: expire approved agent sign-ins: %w", err)
	}
	return nil
}

// execAndExpireApprovedSignIns runs one change and expires unclaimed approvals with it, or neither.
func (db *DB) execAndExpireApprovedSignIns(ctx context.Context, query string, args ...any) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	if err := expireApprovedAgentSignIns(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func scanAgentSignIn(scan func(...any) error) (*AgentSignInRequest, error) {
	var r AgentSignInRequest
	var requested, granted string
	var lastPoll, interval, decidedAt, created, expires int64
	if err := scan(&r.ID, &r.DeviceCodeHash, &r.UserCodeHash, &r.BindingHash, &r.Channel, &r.Name, &r.ClientKind, &r.Description,
		&requested, &r.IP, &r.UserAgent, &r.Status, &r.FailedLookups, &lastPoll, &interval, &r.DecidedBy, &decidedAt, &granted,
		&r.LifetimeDays, &r.AgentID, &created, &expires); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(requested), &r.RequestedAbilities); err != nil {
		return nil, fmt.Errorf("store: unmarshal requested abilities: %w", err)
	}
	if err := json.Unmarshal([]byte(granted), &r.GrantedAbilities); err != nil {
		return nil, fmt.Errorf("store: unmarshal granted abilities: %w", err)
	}
	at := func(ms int64) time.Time {
		if ms == 0 {
			return time.Time{}
		}
		return time.UnixMilli(ms).UTC()
	}
	r.LastPollAt, r.DecidedAt, r.CreatedAt, r.ExpiresAt = at(lastPoll), at(decidedAt), at(created), at(expires)
	r.PollInterval = time.Duration(interval) * time.Second
	return &r, nil
}

func (db *DB) agentSignInWhere(ctx context.Context, where, arg string) (*AgentSignInRequest, error) {
	r, err := scanAgentSignIn(db.QueryRowContext(ctx, `SELECT `+agentSignInColumns+` FROM agent_sign_in_requests WHERE `+where, arg).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentSignInNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get agent sign-in request: %w", err)
	}
	return r, nil
}

// AgentSignInByDeviceHash returns the request whose device code hashes to hash.
func (db *DB) AgentSignInByDeviceHash(ctx context.Context, hash string) (*AgentSignInRequest, error) {
	return db.agentSignInWhere(ctx, `device_code_hash = ?`, hash)
}

// AgentSignInByUserCodeHash returns the request whose user code hashes to hash.
func (db *DB) AgentSignInByUserCodeHash(ctx context.Context, hash string) (*AgentSignInRequest, error) {
	return db.agentSignInWhere(ctx, `user_code_hash = ?`, hash)
}

// ListPendingAgentSignIns returns unlapsed pending requests, oldest first.
func (db *DB) ListPendingAgentSignIns(ctx context.Context, now time.Time) ([]AgentSignInRequest, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+agentSignInColumns+` FROM agent_sign_in_requests WHERE status = ? AND expires_at > ? ORDER BY created_at, id`,
		AgentSignInPending, now.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("store: list agent sign-in requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AgentSignInRequest
	for rows.Next() {
		r, err := scanAgentSignIn(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan agent sign-in request: %w", err)
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list agent sign-in requests: %w", err)
	}
	return out, nil
}

func (db *DB) changeAgentSignIn(ctx context.Context, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: update agent sign-in request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update agent sign-in request: %w", err)
	}
	if n == 0 {
		return ErrAgentSignInState
	}
	return nil
}

// DecideAgentSignIn approves or denies a request that is still pending and unlapsed.
func (db *DB) DecideAgentSignIn(ctx context.Context, id string, d AgentSignInDecision, now time.Time) error {
	status := AgentSignInDenied
	if d.Approve {
		status = AgentSignInApproved
	} else {
		d.GrantedAbilities, d.LifetimeDays = nil, 0
	}
	granted, err := json.Marshal(nonNilSlice(d.GrantedAbilities))
	if err != nil {
		return fmt.Errorf("store: marshal granted abilities: %w", err)
	}
	return db.changeAgentSignIn(ctx, `UPDATE agent_sign_in_requests SET status = ?, decided_by = ?, decided_at = ?, granted_abilities = ?, lifetime_days = ? WHERE id = ? AND status = ? AND expires_at > ?`,
		status, d.DecidedBy, now.UnixMilli(), string(granted), d.LifetimeDays, id, AgentSignInPending, now.UnixMilli())
}

// PaceAgentSignInPoll records a poll. A poll sooner than the interval reports true and doubles the interval up to maxInterval.
func (db *DB) PaceAgentSignInPoll(ctx context.Context, id string, now time.Time, maxInterval time.Duration) (bool, time.Duration, error) {
	ms := now.UnixMilli()
	err := db.changeAgentSignIn(ctx, `UPDATE agent_sign_in_requests SET last_poll_at = ? WHERE id = ? AND (last_poll_at = 0 OR ? - last_poll_at >= poll_interval * 1000)`, ms, id, ms)
	if err == nil {
		return false, 0, nil
	}
	if !errors.Is(err, ErrAgentSignInState) {
		return false, 0, err
	}
	var seconds int64
	err = db.QueryRowContext(ctx, `UPDATE agent_sign_in_requests SET poll_interval = MAX(poll_interval, MIN(poll_interval * 2, ?)), last_poll_at = ? WHERE id = ? RETURNING poll_interval`,
		int64(maxInterval/time.Second), ms, id).Scan(&seconds)
	if errors.Is(err, sql.ErrNoRows) {
		return false, 0, ErrAgentSignInNotFound
	}
	if err != nil {
		return false, 0, fmt.Errorf("store: slow down agent sign-in poll: %w", err)
	}
	return true, time.Duration(seconds) * time.Second, nil
}

// RedeemAgentSignIn claims an approved request exactly once and binds it to agentID.
func (db *DB) RedeemAgentSignIn(ctx context.Context, id, agentID string, now time.Time) error {
	return db.changeAgentSignIn(ctx, `UPDATE agent_sign_in_requests SET status = ?, agent_id = ? WHERE id = ? AND status = ? AND expires_at > ?`,
		AgentSignInRedeemed, agentID, id, AgentSignInApproved, now.UnixMilli())
}

// RecordAgentSignInFailedLookup counts a failed approver attempt; at maxFailed the request dies. It reports whether it is dead.
func (db *DB) RecordAgentSignInFailedLookup(ctx context.Context, id string, maxFailed int) (bool, error) {
	var status string
	err := db.QueryRowContext(ctx, `UPDATE agent_sign_in_requests SET failed_lookups = failed_lookups + 1, status = CASE WHEN status = ? AND failed_lookups + 1 >= ? THEN ? ELSE status END WHERE id = ? RETURNING status`,
		AgentSignInPending, maxFailed, AgentSignInExpired, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrAgentSignInNotFound
	}
	if err != nil {
		return false, fmt.Errorf("store: record agent sign-in failed lookup: %w", err)
	}
	return status == AgentSignInExpired, nil
}
