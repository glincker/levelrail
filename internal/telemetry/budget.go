package telemetry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DiskBudget is the total disk budget of the telemetry database.
type DiskBudget struct {
	// Bytes is the budget; 0 turns it off.
	Bytes int64
	// Enforce allows deleting; without it the budget only reports.
	Enforce bool
	// FloorBytes is what every source keeps no matter how far over budget the database is.
	FloorBytes int64
	// LogRetention is the log, trace and error window, used by the growth forecast.
	LogRetention time.Duration
}

var diskBudgetSource atomic.Pointer[func(context.Context) DiskBudget]

// SetDiskBudgetSource makes every sweep follow fn, so a saved setting applies on the next run.
func SetDiskBudgetSource(fn func(context.Context) DiskBudget) {
	// ref: 4daedb6c3b69
	if fn == nil {
		diskBudgetSource.Store(nil)
		return
	}
	diskBudgetSource.Store(&fn)
}

// CurrentDiskBudget returns the live budget; the zero value (off) without a source.
func CurrentDiskBudget(ctx context.Context) DiskBudget {
	if fn := diskBudgetSource.Load(); fn != nil {
		return (*fn)(ctx)
	}
	return DiskBudget{}
}

// BudgetCut is what one source loses.
type BudgetCut struct {
	Source string
	Rows   int64
	Bytes  int64
	// Until is the time of the newest row the cut reaches; zero when not looked up.
	Until time.Time
	// ResourceIDs lists whose rows the cut reaches; only filled for a preview.
	ResourceIDs []string
}

// BudgetPlan is the ordered cut list that brings the database back under budget.
type BudgetPlan struct {
	BudgetBytes, LiveBytes, TargetBytes int64
	// NeedBytes is what must go to reach the target; UnmetBytes is the part the floors protect.
	NeedBytes, UnmetBytes int64
	Cuts                  []BudgetCut
}

// Over reports whether the database is past its budget.
func (p BudgetPlan) Over() bool { return p.BudgetBytes > 0 && p.LiveBytes > p.BudgetBytes }

var cutOrder = []string{SourceTraces, SourceRequests, SourceLogs, SourceMetrics, SourceErrors}

// PlanCuts orders the cuts: traces first, then request data, logs, metrics and errors, each down to the floor at most.
// A database past its budget is trimmed to targetPercent of it, so the next sweep has headroom.
func PlanCuts(u DiskUsage, b DiskBudget, targetPercent int) BudgetPlan {
	p := BudgetPlan{BudgetBytes: b.Bytes, LiveBytes: u.LiveBytes}
	if !p.Over() {
		return p
	}
	p.TargetBytes = b.Bytes / 100 * int64(targetPercent)
	p.NeedBytes = u.LiveBytes - p.TargetBytes
	need := p.NeedBytes
	for _, name := range cutOrder {
		s := u.Source(name)
		if need <= 0 {
			break
		}
		if s.Rows == 0 || s.Cuttable == 0 || s.Bytes <= b.FloorBytes {
			continue
		}
		perRow := float64(s.Bytes) / float64(s.Rows)
		avail := min(s.Bytes-b.FloorBytes, int64(float64(s.Cuttable)*perRow))
		take := min(avail, need)
		rows := min(int64(math.Ceil(float64(take)/perRow)), s.Cuttable, int64(float64(s.Bytes-b.FloorBytes)/perRow))
		if rows <= 0 {
			continue
		}
		freed := int64(float64(rows) * perRow)
		p.Cuts = append(p.Cuts, BudgetCut{Source: name, Rows: rows, Bytes: freed})
		need -= freed
	}
	p.UnmetBytes = max(need, 0)
	return p
}

// PreviewBudget returns the cut list for b without deleting anything, with the time and resources each cut reaches.
func (db *DB) PreviewBudget(ctx context.Context, b DiskBudget) (BudgetPlan, DiskUsage, error) {
	u, err := db.DiskUsage(ctx)
	if err != nil {
		return BudgetPlan{}, u, err
	}
	p := PlanCuts(u, b, currentCapTargetPercent())
	limits, err := db.cutLimits(ctx)
	if err != nil {
		return p, u, err
	}
	for i := range p.Cuts {
		if err := db.describeCut(ctx, &p.Cuts[i], limits); err != nil {
			return p, u, err
		}
	}
	return p, u, nil
}

func (db *DB) describeCut(ctx context.Context, c *BudgetCut, limits cutLimits) error {
	remaining := c.Rows
	seen := map[string]bool{}
	for _, t := range budgetTables {
		if t.source != c.Source || remaining <= 0 {
			continue
		}
		limit := limits.of(t)
		have, err := db.countRows(ctx, t, limit)
		if err != nil {
			return err
		}
		n := min(have, remaining)
		if n == 0 {
			continue
		}
		bound, err := db.boundary(ctx, t, limit, n)
		if err != nil {
			return err
		}
		cond, args := t.where(limit)
		cond += " AND " + t.key + " <= ?"
		args = append(args, bound)
		var newest sql.NullInt64
		if err := db.QueryRowContext(ctx, `SELECT MAX(`+t.tsCol+`) FROM `+t.table+` WHERE `+cond, args...).Scan(&newest); err != nil {
			return fmt.Errorf("telemetry: preview %s: %w", t.table, err)
		}
		if newest.Valid {
			at := time.Unix(newest.Int64, 0)
			if t.nanos {
				at = time.Unix(0, newest.Int64)
			}
			if at.After(c.Until) {
				c.Until = at.UTC()
			}
		}
		if err := db.collectResources(ctx, `SELECT DISTINCT resource_id FROM `+t.table+` WHERE `+cond, args, seen); err != nil {
			return err
		}
		remaining -= n
	}
	for id := range seen {
		c.ResourceIDs = append(c.ResourceIDs, id)
	}
	sort.Strings(c.ResourceIDs)
	return nil
}

func (db *DB) collectResources(ctx context.Context, query string, args []any, into map[string]bool) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("telemetry: preview resources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("telemetry: scan preview resource: %w", err)
		}
		into[id] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("telemetry: preview resources: %w", err)
	}
	return nil
}

// boundary returns the key of the nth oldest row below limit.
func (db *DB) boundary(ctx context.Context, t budgetTable, limit, n int64) (int64, error) {
	cond, args := t.where(limit)
	var key int64
	err := db.QueryRowContext(ctx, `SELECT `+t.key+` FROM `+t.table+` WHERE `+cond+` ORDER BY `+t.key+` LIMIT 1 OFFSET ?`,
		append(args, n-1)...).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return math.MaxInt64, nil
	}
	if err != nil {
		return 0, fmt.Errorf("telemetry: budget boundary %s: %w", t.table, err)
	}
	return key, nil
}

// ReclaimResult reports one budget pass.
type ReclaimResult struct {
	BeforeBytes, AfterBytes int64
	Deleted                 []BudgetCut
	// Done is true when the database is within budget; otherwise the next pass continues.
	Done       bool
	UnmetBytes int64
}

// ReclaimBudget deletes the oldest rows in small batches until the plan is met or the sweep time budget ends.
// It does nothing unless the budget is set and enforced.
func (db *DB) ReclaimBudget(ctx context.Context, b DiskBudget) (ReclaimResult, error) {
	var res ReclaimResult
	if b.Enforce {
		db.budgetMu.Lock()
		defer db.budgetMu.Unlock()
	}
	live, err := db.LiveBytes(ctx)
	if err != nil {
		return res, err
	}
	res.BeforeBytes, res.AfterBytes = live, live
	res.Done = b.Bytes <= 0 || live <= b.Bytes
	if res.Done || !b.Enforce {
		return res, nil
	}
	u, err := db.DiskUsage(ctx)
	if err != nil {
		return res, err
	}
	plan := PlanCuts(u, b, currentCapTargetPercent())
	res.UnmetBytes = plan.UnmetBytes
	deadline := time.Now().Add(currentRetentionTuning().SweepBudget)
	for _, c := range plan.Cuts {
		n, err := db.applyCut(ctx, c, deadline)
		if n > 0 {
			res.Deleted = append(res.Deleted, BudgetCut{Source: c.Source, Rows: n, Bytes: shareBytes(c.Bytes, n, c.Rows)})
		}
		if err != nil {
			return res, err
		}
		if c.Source == SourceLogs && n > 0 {
			if err := db.mergeLogIndex(ctx); err != nil {
				return res, err
			}
		}
		if !time.Now().Before(deadline) {
			break
		}
	}
	if len(res.Deleted) > 0 {
		if err := db.releaseFreePages(ctx, deadline); err != nil {
			return res, err
		}
		_, _ = db.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
	}
	if res.AfterBytes, err = db.LiveBytes(ctx); err != nil {
		return res, err
	}
	res.Done = res.AfterBytes <= b.Bytes
	return res, nil
}

// shareBytes is total*part/whole through a 128 bit product, so large databases cannot overflow it.
func shareBytes(total, part, whole int64) int64 {
	if total <= 0 || part <= 0 || whole <= 0 {
		return 0
	}
	if part >= whole {
		return total
	}
	hi, lo := bits.Mul64(uint64(total), uint64(part))
	q, _ := bits.Div64(hi, lo, uint64(whole))
	return int64(q) //nolint:gosec // q is below total because part is below whole
}

// applyCut deletes up to c.Rows of the source's oldest rows, table by table.
func (db *DB) applyCut(ctx context.Context, c BudgetCut, deadline time.Time) (int64, error) {
	tune := currentRetentionTuning()
	var total int64
	for _, t := range budgetTables {
		if t.source != c.Source {
			continue
		}
		// Limits are read per table so a rollup that ran meanwhile is respected, never assumed.
		limits, err := db.cutLimits(ctx)
		if err != nil {
			return total, err
		}
		limit := limits.of(t)
		for total < c.Rows {
			n, err := db.deleteOldest(ctx, t, limit, min(int64(tune.BatchRows), c.Rows-total))
			if err != nil {
				return total, err
			}
			total += n
			if n == 0 || !time.Now().Before(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return total, fmt.Errorf("telemetry: budget reclaim: %w", ctx.Err())
			case <-time.After(tune.Pause):
			}
		}
		if total >= c.Rows || !time.Now().Before(deadline) {
			break
		}
	}
	return total, nil
}

func (db *DB) deleteOldest(ctx context.Context, t budgetTable, limit, n int64) (int64, error) {
	pk, err := db.primaryKey(ctx, t.table)
	if err != nil {
		return 0, err
	}
	// Full keys, not a key boundary: rows tied on the order key would otherwise overshoot the batch and the floor.
	cond, args := t.where(limit)
	res, err := db.ExecContext(ctx, `DELETE FROM `+t.table+` WHERE (`+pk+`) IN (SELECT `+pk+` FROM `+t.table+
		` WHERE `+cond+` ORDER BY `+t.key+` LIMIT ?)`, append(args, n)...)
	if err != nil {
		return 0, fmt.Errorf("telemetry: budget delete %s: %w", t.table, err)
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("telemetry: budget rows affected: %w", err)
	}
	return deleted, nil
}

// primaryKeys caches each budget table's key columns; the schema is fixed for the process lifetime.
var primaryKeys sync.Map

// primaryKey returns the table's primary key columns, or rowid when it has none declared.
func (db *DB) primaryKey(ctx context.Context, table string) (string, error) {
	if v, ok := primaryKeys.Load(table); ok {
		return v.(string), nil
	}
	rows, err := db.QueryContext(ctx, `SELECT name, pk FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk`, table)
	if err != nil {
		return "", fmt.Errorf("telemetry: primary key %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	var cols []string
	for rows.Next() {
		var name string
		var pos int
		if err := rows.Scan(&name, &pos); err != nil {
			return "", fmt.Errorf("telemetry: scan primary key %s: %w", table, err)
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("telemetry: primary key %s: %w", table, err)
	}
	pk := "rowid"
	if len(cols) > 0 {
		pk = strings.Join(cols, ", ")
	}
	primaryKeys.Store(table, pk)
	return pk, nil
}

// logIndexMergePages bounds one full text index merge; negative asks FTS5 to merge every segment incrementally.
const logIndexMergePages = -500

// mergeLogIndex folds delete markers into the log search index so the freed space is really released.
func (db *DB) mergeLogIndex(ctx context.Context) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO log_entries_fts(log_entries_fts, rank) VALUES('merge', ?)`, logIndexMergePages); err != nil {
		return fmt.Errorf("telemetry: merge log index: %w", err)
	}
	return nil
}

// releaseFreePages hands free pages back in chunks; databases without incremental vacuum reuse them instead.
func (db *DB) releaseFreePages(ctx context.Context, deadline time.Time) error {
	tune := currentRetentionTuning()
	for {
		p, err := db.pageStats(ctx)
		if err != nil {
			return err
		}
		if p.mode != 2 || p.free == 0 {
			return nil
		}
		// The pragma frees one page per result row, so the rows must be drained.
		rows, err := db.DB.QueryContext(ctx, fmt.Sprintf(`PRAGMA incremental_vacuum(%d)`, tune.BatchRows))
		if err != nil {
			return fmt.Errorf("telemetry: incremental vacuum: %w", err)
		}
		for rows.Next() {
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("telemetry: incremental vacuum: %w", ctx.Err())
		case <-time.After(tune.Pause):
		}
	}
}

// describeSources renders deleted cuts for the sweep log.
func describeSources(cuts []BudgetCut) string {
	parts := make([]string, 0, len(cuts))
	for _, c := range cuts {
		parts = append(parts, fmt.Sprintf("%s=%d", c.Source, c.Rows))
	}
	return strings.Join(parts, " ")
}
