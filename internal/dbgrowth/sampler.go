// Package dbgrowth records table and index sizes on a slow interval so growth can be charted.
package dbgrowth

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
)

// Source is one running SQL database to sample.
type Source struct {
	Name   string
	Engine string
	Target dbviewer.Target
}

// Lister returns the databases that are running now; stopped ones are absent.
type Lister interface {
	RunningDatabases(ctx context.Context) ([]Source, error)
}

// Saver is the store surface the sampler writes to.
type Saver interface {
	SaveGrowthPass(ctx context.Context, database string, at time.Time, rows []store.GrowthSample) error
	PruneGrowth(ctx context.Context, before time.Time) (int64, error)
	NewestGrowthAt(ctx context.Context) (time.Time, bool, error)
}

// Config is read before every pass so a saved setting applies live.
type Config struct {
	Interval     time.Duration
	Retention    time.Duration
	MaxObjects   int
	MaxDatabases int
	Timeout      time.Duration
}

// Sampler walks the running databases once per interval.
type Sampler struct {
	src  Lister
	out  Saver
	cfg  func() Config
	log  *slog.Logger
	now  func() time.Time
	pass sync.Mutex
	// last is when each database was last attempted, so a per pass cap rotates through all of them.
	last map[string]time.Time
}

// New builds a Sampler; cfg is called before each pass.
func New(src Lister, out Saver, cfg func() Config, log *slog.Logger) *Sampler {
	if log == nil {
		log = slog.Default()
	}
	return &Sampler{src: src, out: out, cfg: cfg, log: log, now: time.Now, last: map[string]time.Time{}}
}

// Run samples until ctx ends. The first wait counts from the newest stored sample, so frequent restarts still sample.
func (s *Sampler) Run(ctx context.Context) {
	wait := s.firstWait(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		s.Pass(ctx)
		wait = max(s.cfg().Interval, minWait)
	}
}

const minWait = time.Minute

func (s *Sampler) firstWait(ctx context.Context) time.Duration {
	interval := max(s.cfg().Interval, minWait)
	at, ok, err := s.out.NewestGrowthAt(ctx)
	if err != nil || !ok {
		return minWait
	}
	return min(interval, max(minWait, interval-s.now().Sub(at)))
}

// Pass samples every running database once. It returns false when another pass already runs.
func (s *Sampler) Pass(ctx context.Context) bool {
	if !s.pass.TryLock() {
		return false
	}
	defer s.pass.Unlock()
	cfg := s.cfg()
	srcs, err := s.src.RunningDatabases(ctx)
	if err != nil {
		s.log.Warn("db growth: list databases", "err", err)
		return true
	}
	if cfg.MaxDatabases > 0 && len(srcs) > cfg.MaxDatabases {
		// Oldest attempt first, never sampled before anything else, so no database is starved by the cap.
		sort.SliceStable(srcs, func(i, j int) bool {
			a, b := s.last[srcs[i].Name], s.last[srcs[j].Name]
			if !a.Equal(b) {
				return a.Before(b)
			}
			return srcs[i].Name < srcs[j].Name
		})
		srcs = srcs[:cfg.MaxDatabases]
	}
	for _, src := range srcs {
		if ctx.Err() != nil {
			return true
		}
		s.last[src.Name] = s.now()
		s.sampleOne(ctx, cfg, src)
	}
	if cfg.Retention > 0 {
		if _, err := s.out.PruneGrowth(ctx, s.now().Add(-cfg.Retention)); err != nil {
			s.log.Warn("db growth: prune", "err", err)
		}
	}
	return true
}

func (s *Sampler) sampleOne(ctx context.Context, cfg Config, src Source) {
	qctx, cancel := context.WithTimeout(ctx, cfg.Timeout*3)
	defer cancel()
	t := src.Target
	t.Limits.Timeout = cfg.Timeout
	// The row cap follows the object setting so values above the viewer default are honored.
	t.Limits.MaxRows = cfg.MaxObjects
	rows, err := Collect(qctx, t, cfg.MaxObjects)
	if err != nil {
		// Error text can carry connection detail, so only the database name is logged.
		s.log.Warn("db growth: sample failed", "database", src.Name)
		return
	}
	if err := s.out.SaveGrowthPass(ctx, src.Name, s.now(), rows); err != nil {
		s.log.Warn("db growth: save failed", "database", src.Name)
		return
	}
	s.log.Debug("db growth: sampled", "database", src.Name, "objects", len(rows))
}

const pgFilter = `n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%' AND n.nspname NOT LIKE 'pg_temp%'`

// Postgres sizes: the table row is heap plus toast, each index is its own row. Fixed SELECTs, only the integer cap is interpolated.
func postgresSQL(limit int) string {
	return `SELECT s, t, i, b FROM (
SELECT n.nspname AS s, c.relname AS t, '' AS i, pg_table_size(c.oid) AS b FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r','m','p') AND ` + pgFilter + `
UNION ALL
SELECT n.nspname, t.relname, c.relname, pg_relation_size(c.oid) FROM pg_index x JOIN pg_class c ON c.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid JOIN pg_namespace n ON n.oid = t.relnamespace WHERE ` + pgFilter + `) u
ORDER BY b DESC, s, t, i LIMIT ` + strconv.Itoa(limit)
}

const mysqlFilter = `table_schema NOT IN ('mysql','information_schema','performance_schema','sys')`

func mysqlTablesSQL(limit int) string {
	return `SELECT table_schema, table_name, COALESCE(data_length,0), COALESCE(index_length,0) FROM information_schema.tables
WHERE table_type = 'BASE TABLE' AND ` + mysqlFilter + ` ORDER BY COALESCE(data_length,0) + COALESCE(index_length,0) DESC, table_schema, table_name LIMIT ` + strconv.Itoa(limit)
}

// Per index pages come from InnoDB statistics, which the sampling user may not be able to read.
func mysqlIndexesSQL(limit int) string {
	return `SELECT database_name, table_name, index_name, stat_value * @@innodb_page_size FROM mysql.innodb_index_stats
WHERE stat_name = 'size' AND ` + strings.ReplaceAll(mysqlFilter, "table_schema", "database_name") + ` ORDER BY 4 DESC LIMIT ` + strconv.Itoa(limit)
}

// Collect reads sizes with read-only queries, at most limit rows per query.
func Collect(ctx context.Context, t dbviewer.Target, limit int) ([]store.GrowthSample, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("dbgrowth: object cap must be positive")
	}
	switch t.Dialect {
	case dbviewer.DialectPostgres:
		res, err := t.RunTrusted(ctx, postgresSQL(limit))
		if err != nil {
			return nil, err
		}
		return parseRows(res), nil
	case dbviewer.DialectMySQL, dbviewer.DialectMariaDB:
		return collectMySQL(ctx, t, limit)
	}
	return nil, fmt.Errorf("dbgrowth: unsupported dialect %q", t.Dialect)
}

func collectMySQL(ctx context.Context, t dbviewer.Target, limit int) ([]store.GrowthSample, error) {
	res, err := runMySQLTables(ctx, t, limit)
	if err != nil {
		return nil, err
	}
	var out []store.GrowthSample
	idxTotal := map[string]int64{}
	for _, r := range res.Rows {
		data, idx := toInt(cell(r, 2)), toInt(cell(r, 3))
		out = append(out, store.GrowthSample{Schema: cell(r, 0), Table: cell(r, 1), SizeBytes: data})
		idxTotal[cell(r, 0)+"\x00"+cell(r, 1)] = idx
	}
	if ir, err := t.RunTrusted(ctx, mysqlIndexesSQL(limit)); err == nil {
		return append(out, parseRows(ir)...), nil
	}
	// Without index statistics the combined index size is kept as one row per table.
	for _, r := range res.Rows {
		if idx := idxTotal[cell(r, 0)+"\x00"+cell(r, 1)]; idx > 0 {
			out = append(out, store.GrowthSample{Schema: cell(r, 0), Table: cell(r, 1), IndexName: AllIndexes, SizeBytes: idx})
		}
	}
	return out, nil
}

// MySQL 8 caches information_schema table statistics for a day, which would flatten the history, so the cache is bypassed
// for this session; servers without the variable (5.7, MariaDB) take the plain query.
func runMySQLTables(ctx context.Context, t dbviewer.Target, limit int) (dbviewer.Result, error) {
	q := mysqlTablesSQL(limit)
	if t.Dialect == dbviewer.DialectMySQL {
		if res, err := t.RunTrusted(ctx, "SET SESSION information_schema_stats_expiry=0;\n"+q); err == nil {
			return res, nil
		}
	}
	return t.RunTrusted(ctx, q)
}

// AllIndexes names the combined index row used when per index sizes are not readable.
const AllIndexes = "(all indexes)"

func parseRows(res dbviewer.Result) []store.GrowthSample {
	out := make([]store.GrowthSample, 0, len(res.Rows))
	for _, r := range res.Rows {
		out = append(out, store.GrowthSample{Schema: cell(r, 0), Table: cell(r, 1), IndexName: cell(r, 2), SizeBytes: toInt(cell(r, 3))})
	}
	return out
}

func cell(row []*string, i int) string {
	if i < len(row) && row[i] != nil {
		return *row[i]
	}
	return ""
}

func toInt(s string) int64 {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	// MySQL may return a decimal for a product with the page size.
	if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 {
		return int64(f)
	}
	return 0
}
