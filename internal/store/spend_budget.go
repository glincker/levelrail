package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Spend budget scope types and enforcement modes. A project scope is stored but not enforced yet.
const (
	SpendScopeInstance = "instance"
	SpendScopeTeam     = "team"
	SpendScopeUser     = "user"
	SpendScopeProject  = "project"

	SpendEnforcementLock = "lock"
	SpendEnforcementWarn = "warn"

	SpendPeriodMonthly = "monthly"

	SpendEventWarn    = "warn"
	SpendEventLocked  = "locked"
	SpendEventRefused = "refused"
	SpendEventChanged = "changed"
)

// SpendBudget limits what one scope may commit per period. Money is integer millionths of Currency.
type SpendBudget struct {
	ID                   string
	ScopeType            string
	ScopeID              string
	Provider             string
	Period               string
	AmountMicros         int64
	Currency             string
	Enforcement          string
	WarnThresholdPercent int
	// MaxPricePerServerMicros of 0 means no per server cap.
	MaxPricePerServerMicros int64
	Note                    string
	Version                 int
	CreatedBy               string
	CreatedAt               time.Time
	UpdatedBy               string
	UpdatedAt               time.Time
}

// SpendBudgetEvent is one state change or refusal of the spend lock.
type SpendBudgetEvent struct {
	ID        string
	BudgetID  string
	Event     string
	Detail    string
	CreatedAt time.Time
}

var (
	// ErrSpendBudgetNotFound is returned when no budget matches.
	ErrSpendBudgetNotFound = errors.New("store: spend budget not found")
	// ErrSpendBudgetVersionConflict means the caller edited a stale copy.
	ErrSpendBudgetVersionConflict = errors.New("store: spend budget version conflict")
)

const spendBudgetColumns = `id, scope_type, scope_id, provider, period, amount_micros, currency, enforcement, warn_threshold_percent, max_price_per_server_micros, note, version, created_by, created_at, updated_by, updated_at`

// PutSpendBudget creates a budget or updates the one with the same scope, provider and period, keeping its id and
// bumping its version. expectVersion above 0 refuses the write unless the stored version still equals it.
func (db *DB) PutSpendBudget(ctx context.Context, b SpendBudget, expectVersion int) (SpendBudget, error) {
	// ref: a902dea64435
	for attempt := 0; attempt < 2; attempt++ {
		res, err := db.ExecContext(ctx, `
			UPDATE spend_budgets SET amount_micros = ?, currency = ?, enforcement = ?, warn_threshold_percent = ?,
				max_price_per_server_micros = ?, note = ?, updated_by = ?, updated_at = ?, version = version + 1
			WHERE scope_type = ? AND scope_id = ? AND provider = ? AND period = ? AND (? = 0 OR version = ?)
		`, b.AmountMicros, b.Currency, b.Enforcement, b.WarnThresholdPercent, b.MaxPricePerServerMicros, b.Note, b.UpdatedBy, formatTime(b.UpdatedAt),
			b.ScopeType, b.ScopeID, b.Provider, b.Period, expectVersion, expectVersion)
		if err != nil {
			return SpendBudget{}, fmt.Errorf("store: update spend budget: %w", err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return db.spendBudgetByKey(ctx, b)
		}
		if expectVersion > 0 {
			return SpendBudget{}, ErrSpendBudgetVersionConflict
		}
		_, err = db.ExecContext(ctx, `INSERT INTO spend_budgets (`+spendBudgetColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
			b.ID, b.ScopeType, b.ScopeID, b.Provider, b.Period, b.AmountMicros, b.Currency, b.Enforcement, b.WarnThresholdPercent,
			b.MaxPricePerServerMicros, b.Note, b.CreatedBy, formatTime(b.CreatedAt), b.UpdatedBy, formatTime(b.UpdatedAt))
		if err == nil {
			return db.spendBudgetByKey(ctx, b)
		}
		// A concurrent insert of the same key makes the retry an update.
		if !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return SpendBudget{}, fmt.Errorf("store: insert spend budget: %w", err)
		}
	}
	return SpendBudget{}, ErrSpendBudgetVersionConflict
}

func (db *DB) spendBudgetByKey(ctx context.Context, b SpendBudget) (SpendBudget, error) {
	row := db.QueryRowContext(ctx, `SELECT `+spendBudgetColumns+` FROM spend_budgets WHERE scope_type = ? AND scope_id = ? AND provider = ? AND period = ?`,
		b.ScopeType, b.ScopeID, b.Provider, b.Period)
	out, err := scanSpendBudget(row.Scan)
	if err != nil {
		return SpendBudget{}, fmt.Errorf("store: reload spend budget: %w", err)
	}
	return out, nil
}

// GetSpendBudget returns one budget by id or ErrSpendBudgetNotFound.
func (db *DB) GetSpendBudget(ctx context.Context, id string) (SpendBudget, error) {
	row := db.QueryRowContext(ctx, `SELECT `+spendBudgetColumns+` FROM spend_budgets WHERE id = ?`, id)
	b, err := scanSpendBudget(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return SpendBudget{}, ErrSpendBudgetNotFound
	}
	if err != nil {
		return SpendBudget{}, fmt.Errorf("store: get spend budget %q: %w", id, err)
	}
	return b, nil
}

// ListSpendBudgets returns every budget ordered by scope then provider.
func (db *DB) ListSpendBudgets(ctx context.Context) ([]SpendBudget, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+spendBudgetColumns+` FROM spend_budgets ORDER BY scope_type, scope_id, provider, period`)
	if err != nil {
		return nil, fmt.Errorf("store: list spend budgets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SpendBudget
	for rows.Next() {
		b, err := scanSpendBudget(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan spend budget: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate spend budgets: %w", err)
	}
	return out, nil
}

// DeleteSpendBudget removes one budget by id.
func (db *DB) DeleteSpendBudget(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM spend_budgets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete spend budget %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrSpendBudgetNotFound, "delete spend budget %q", id)
}

// AddSpendBudgetEvent records one state change or refusal.
func (db *DB) AddSpendBudgetEvent(ctx context.Context, e SpendBudgetEvent) error {
	_, err := db.ExecContext(ctx, `INSERT INTO spend_budget_events (id, budget_id, event, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		e.ID, e.BudgetID, e.Event, e.Detail, formatTime(e.CreatedAt))
	if err != nil {
		return fmt.Errorf("store: add spend budget event: %w", err)
	}
	return nil
}

// ListSpendBudgetEvents returns the newest events of one budget, or of all budgets when budgetID is empty.
func (db *DB) ListSpendBudgetEvents(ctx context.Context, budgetID string, limit int) ([]SpendBudgetEvent, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, budget_id, event, detail, created_at FROM spend_budget_events
		WHERE (? = '' OR budget_id = ?) ORDER BY created_at DESC, id DESC LIMIT ?`, budgetID, budgetID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list spend budget events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SpendBudgetEvent
	for rows.Next() {
		var e SpendBudgetEvent
		var at string
		if err := rows.Scan(&e.ID, &e.BudgetID, &e.Event, &e.Detail, &at); err != nil {
			return nil, fmt.Errorf("store: scan spend budget event: %w", err)
		}
		if e.CreatedAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("store: parse spend budget event time: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func scanSpendBudget(scan func(dest ...any) error) (SpendBudget, error) {
	var (
		b                    SpendBudget
		createdAt, updatedAt string
	)
	if err := scan(&b.ID, &b.ScopeType, &b.ScopeID, &b.Provider, &b.Period, &b.AmountMicros, &b.Currency, &b.Enforcement, &b.WarnThresholdPercent,
		&b.MaxPricePerServerMicros, &b.Note, &b.Version, &b.CreatedBy, &createdAt, &b.UpdatedBy, &updatedAt); err != nil {
		return SpendBudget{}, err
	}
	var err error
	if b.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return SpendBudget{}, fmt.Errorf("parse created_at: %w", err)
	}
	if b.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return SpendBudget{}, fmt.Errorf("parse updated_at: %w", err)
	}
	return b, nil
}
