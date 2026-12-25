package dbcollation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
)

// Kinds of a problem that kept a database from being accepted.
const (
	ProblemDuplicates  = "duplicates"
	ProblemExclusion   = "needs_blocking"
	ProblemLockWait    = "lock_wait"
	ProblemTimeLimit   = "time_limit"
	ProblemDisk        = "disk"
	ProblemUnsupported = "unsupported"
	ProblemFailed      = "failed"
	ProblemLeftover    = "leftover"
	ProblemPartition   = "partition"
	ProblemUnchecked   = "partition_unchecked"
	ProblemNotAccepted = "not_accepted"
	ProblemSearchPath  = "search_path"
)

const (
	codeUnique      = "23505"
	codeExclusion   = "23P01"
	codeLock        = "55P03"
	codeCanceled    = "57014"
	codeDiskFull    = "53100"
	codeUnsupported = "0A000"
	codeNoObject    = "42704"
	codeNoTable     = "42P01"
	codeNoFunction  = "42883"

	cancelEvery = time.Second
)

// ErrStopped ends a run a person stopped.
var ErrStopped = errors.New("stopped")

// Problem names the object, never a row value.
type Problem struct {
	Kind       string `json:"kind"`
	Database   string `json:"database"`
	Schema     string `json:"schema,omitempty"`
	Table      string `json:"table,omitempty"`
	Index      string `json:"index,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Columns    string `json:"columns,omitempty"`
	// Groups is how many different keys occur more than once, missing when it was not counted.
	Groups  *int64 `json:"groups,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`

	byHand string
}

// Progress is a snapshot of a run.
type Progress struct {
	Total      int       `json:"total"`
	Done       int       `json:"done"`
	TotalBytes int64     `json:"total_bytes"`
	DoneBytes  int64     `json:"done_bytes"`
	Database   string    `json:"database,omitempty"`
	Current    string    `json:"current,omitempty"`
	Accepted   []string  `json:"accepted"`
	Problems   []Problem `json:"problems"`
}

// Options steer one run.
type Options struct {
	RunID string
	// AllowBlocking also rebuilds exclusion constraints, which blocks reads and writes of their table meanwhile.
	AllowBlocking bool
	// RemoveLeftovers drops the unfinished index copies the reviewed plan listed.
	RemoveLeftovers bool
	LockWait        time.Duration
	IndexTimeout    time.Duration
	CountTimeout    time.Duration
	// DiskPercent is the free space needed, as a share of the index that is rebuilt.
	DiskPercent  int
	MinFreeBytes int64
	// Recheck runs before every change and ends the run when it fails.
	Recheck func(context.Context) error
	Stop    <-chan struct{}
	// Rebuilt is told each finished index, see RebuiltKey.
	Rebuilt func(key string)
	Report  func(Progress)
}

type rebuild struct {
	s   Server
	rep Report
	o   Options
	p   Progress
	app string
}

// NeedBytes is the free disk space the largest rebuild needs.
func NeedBytes(largest int64, percent int, minFree int64) int64 {
	// ref: fe1051f56278
	return largest/100*int64(percent) + minFree
}

// Rebuild works through a reviewed report, one index at a time. It accepts a database's new version only
// when all of its indexes were rebuilt and read back as usable. Problems are collected; an error ends the run.
func Rebuild(ctx context.Context, s Server, rep Report, o Options) (Progress, error) {
	r := &rebuild{s: s, rep: rep, o: o, app: rebuildAppPrefix + o.RunID, p: Progress{Accepted: []string{}, Problems: []Problem{}}}
	r.p.Total, r.p.TotalBytes, _ = rep.Totals()
	r.tell()
	for _, d := range rep.Databases {
		if err := r.database(ctx, d); err != nil {
			r.p.Current = ""
			r.tell()
			return r.p, err
		}
	}
	r.p.Database, r.p.Current = "", ""
	r.tell()
	return r.p, nil
}

func (r *rebuild) tell() {
	if r.o.Report == nil {
		return
	}
	p := r.p
	p.Accepted, p.Problems = slices.Clone(p.Accepted), slices.Clone(p.Problems)
	r.o.Report(p)
}

func (r *rebuild) stopped() bool {
	select {
	case <-r.o.Stop:
		return true
	default:
		return false
	}
}

func (r *rebuild) gate(ctx context.Context) error {
	if r.stopped() {
		return ErrStopped
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("rebuild: %w", err)
	}
	if r.o.Recheck != nil {
		ctx, cancel := context.WithTimeout(ctx, r.s.readLimit)
		defer cancel()
		return r.o.Recheck(ctx)
	}
	return nil
}

func (r *rebuild) problem(p Problem) {
	p.Message = describe(p)
	r.p.Problems = append(r.p.Problems, p)
	r.tell()
}

func (r *rebuild) database(ctx context.Context, d Database) error {
	r.p.Database = d.Name
	if r.o.RemoveLeftovers {
		for _, i := range d.Invalid {
			if !i.Leftover {
				continue
			}
			if err := r.gate(ctx); err != nil {
				return err
			}
			err := r.dropLeftover(ctx, d.Name, i.OID)
			if err != nil && !isSQL(err) {
				return err
			}
			if err != nil {
				r.problem(Problem{Kind: ProblemLeftover, Database: d.Name, Schema: i.Schema, Table: i.Table, Index: i.Name})
			}
		}
	}
	if d.State != StateChanged && d.State != StateUnknown {
		return nil
	}
	before := len(r.p.Problems)
	list := slices.Clone(d.Indexes)
	slices.SortStableFunc(list, func(a, b Index) int { return cmp.Compare(a.Bytes, b.Bytes) })
	for _, i := range list {
		if err := r.gate(ctx); err != nil {
			return err
		}
		if err := r.index(ctx, d.Name, i); err != nil {
			return err
		}
	}
	r.p.Current = ""
	r.tell()
	if err := r.partitions(ctx, d); err != nil {
		return err
	}
	if len(r.p.Problems) > before {
		return nil
	}
	if err := r.gate(ctx); err != nil {
		return err
	}
	return r.accept(ctx, d)
}

func isSQL(err error) bool {
	var se *SQLError
	return errors.As(err, &se)
}

// run bounds every statement of script inside Postgres and the whole call from here.
func (r *rebuild) run(ctx context.Context, database string, limit time.Duration, script string) (string, error) {
	return r.s.run(ctx, database, r.app, limit,
		"SET lock_timeout = '"+seconds(r.o.LockWait)+"';\nSET statement_timeout = '"+seconds(limit)+"';\n"+script)
}

func (r *rebuild) index(ctx context.Context, database string, i Index) error {
	at := Problem{Database: database, Schema: i.Schema, Table: i.Table, Index: i.Name, Constraint: i.Constraint, Columns: i.Columns}
	if i.Exclusion && !r.o.AllowBlocking {
		at.Kind = ProblemExclusion
		r.problem(at)
		return nil
	}
	r.p.Current = i.Schema + "." + i.Name
	r.tell()
	free, err := r.s.freeBytes(ctx)
	if err != nil {
		return err
	}
	if free < NeedBytes(i.Bytes, r.o.DiskPercent, r.o.MinFreeBytes) {
		at.Kind = ProblemDisk
		r.problem(at)
		return nil
	}
	before, err := r.tableIndexes(ctx, database, i.TableOID)
	if err != nil {
		return fmt.Errorf("read the table's indexes: %w", err)
	}
	if !slices.ContainsFunc(before, func(t tableIndex) bool { return t.key() == i.key() }) {
		// Dropped or rebuilt by someone else since the plan, the last reading decides.
		return nil
	}
	runErr := r.reindex(ctx, database, i)
	if runErr != nil && !isSQL(runErr) {
		return runErr
	}
	if runErr == nil {
		after, err := r.tableIndexes(ctx, database, i.TableOID)
		if err != nil {
			return fmt.Errorf("check the rebuilt index: %w", err)
		}
		n := slices.IndexFunc(after, func(t tableIndex) bool { return t.Name == i.Name })
		if n < 0 || !after[n].Usable || after[n].key() == i.key() {
			at.Kind = ProblemFailed
			r.problem(at)
			return nil
		}
		if r.o.Rebuilt != nil {
			r.o.Rebuilt(RebuiltKey(database, after[n].key()))
		}
		r.p.Done++
		r.p.DoneBytes += i.Bytes
		r.tell()
		return nil
	}
	if err := r.cleanup(ctx, database, i, before); err != nil {
		return err
	}
	var se *SQLError
	errors.As(runErr, &se)
	at.Code = se.Code
	switch se.Code {
	case codeUnique, codeExclusion:
		at.Kind = ProblemDuplicates
		at.Groups = r.countDuplicates(ctx, database, i)
	case codeLock:
		at.Kind = ProblemLockWait
	case codeCanceled:
		if r.stopped() {
			return ErrStopped
		}
		at.Kind = ProblemTimeLimit
	case codeDiskFull:
		at.Kind = ProblemDisk
	case codeUnsupported:
		at.Kind = ProblemUnsupported
	case codeNoObject, codeNoTable, codeNoFunction:
		now, err := r.tableIndexes(ctx, database, i.TableOID)
		if err != nil {
			return fmt.Errorf("look for the index: %w", err)
		}
		if !slices.ContainsFunc(now, func(t tableIndex) bool { return t.OID == i.OID }) {
			return nil
		}
		at.Kind = ProblemSearchPath
		// From 17 on Postgres sets the same search path itself, so doing it by hand fails too.
		if r.rep.Major < 17 {
			at.byHand = "REINDEX INDEX CONCURRENTLY " + dbaccess.QuoteIdent(i.Schema) + "." + dbaccess.QuoteIdent(i.Name) + ";"
		}
	default:
		at.Kind = ProblemFailed
	}
	r.problem(at)
	return nil
}

func (r *rebuild) reindex(ctx context.Context, database string, i Index) error {
	mode := "CONCURRENTLY "
	if i.Exclusion {
		mode = ""
	}
	_, err := r.stoppable(ctx, database, r.o.IndexTimeout, "REINDEX INDEX "+mode+dbaccess.QuoteIdent(i.Schema)+"."+dbaccess.QuoteIdent(i.Name)+";\n")
	return err
}

// stoppable blocks until Postgres is done. Ending the exec would leave the statement running, so a stop
// cancels it inside Postgres instead.
func (r *rebuild) stoppable(ctx context.Context, database string, limit time.Duration, script string) (string, error) {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-done:
			return
		case <-r.o.Stop:
		}
		t := time.NewTicker(cancelEvery)
		defer t.Stop()
		for {
			// The name is a fixed prefix and a run id this server made.
			_, _ = r.s.run(ctx, r.s.user, checkApp, r.s.readLimit, "SELECT count(pg_cancel_backend(pid)) FROM pg_stat_activity WHERE application_name = "+dbaccess.QuoteLiteral(r.app)+";\n")
			select {
			case <-done:
				return
			case <-t.C:
			}
		}
	}()
	out, err := r.run(ctx, database, limit, script)
	close(done)
	<-finished
	return out, err
}

type tableIndex struct {
	OID    int64  `json:"oid"`
	File   int64  `json:"file"`
	Name   string `json:"name"`
	Usable bool   `json:"usable"`
}

func (t tableIndex) key() string { return Index{OID: t.OID, File: t.File}.key() }

func (r *rebuild) tableIndexes(ctx context.Context, database string, table int64) ([]tableIndex, error) {
	return readJSON[[]tableIndex](ctx, r.s, database, fmt.Sprintf(`SELECT coalesce(json_agg(json_build_object('oid', c.oid::bigint, 'file', c.relfilenode::bigint,
  'name', c.relname, 'usable', i.indisvalid AND i.indisready)), '[]'::json)
FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE i.indrelid = %d;
`, table))
}

// cleanup removes the unfinished copies this attempt made. Any that existed before are left alone.
func (r *rebuild) cleanup(ctx context.Context, database string, i Index, before []tableIndex) error {
	left, err := r.newLeftovers(ctx, database, i, before)
	if err != nil {
		return err
	}
	for _, t := range left {
		if err := r.dropLeftover(ctx, database, t.OID); err != nil && !isSQL(err) {
			return err
		}
	}
	if len(left) == 0 {
		return nil
	}
	if left, err = r.newLeftovers(ctx, database, i, before); err != nil {
		return err
	}
	for _, t := range left {
		r.problem(Problem{Kind: ProblemLeftover, Database: database, Schema: i.Schema, Table: i.Table, Index: t.Name})
	}
	return nil
}

func (r *rebuild) newLeftovers(ctx context.Context, database string, i Index, before []tableIndex) ([]tableIndex, error) {
	now, err := r.tableIndexes(ctx, database, i.TableOID)
	if err != nil {
		return nil, fmt.Errorf("look for unfinished index copies: %w", err)
	}
	return slices.DeleteFunc(now, func(t tableIndex) bool {
		return t.Usable || !copyOf(t.Name, i.Name) || slices.ContainsFunc(before, func(b tableIndex) bool { return b.OID == t.OID && !b.Usable })
	}), nil
}

// copyOf matches the names Postgres gives to a copy of index: the name, shortened to fit, and a suffix.
func copyOf(name, index string) bool {
	for _, suffix := range []string{"_ccnew", "_ccold"} {
		if at := strings.LastIndex(name, suffix); at > 0 && strings.Trim(name[at+len(suffix):], "0123456789") == "" {
			return strings.HasPrefix(index, name[:at])
		}
	}
	return false
}

// dropLeftover drops by id, and only while the index is still an unusable copy.
func (r *rebuild) dropLeftover(ctx context.Context, database string, oid int64) error {
	_, err := r.run(ctx, database, r.o.IndexTimeout, fmt.Sprintf(`SELECT format('DROP INDEX CONCURRENTLY IF EXISTS %%I.%%I', n.nspname, c.relname)
FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE i.indexrelid = %d AND NOT i.indisvalid AND c.relname ~ '_cc(new|old)[0-9]*$'
\gexec
`, oid))
	return err
}

// countDuplicates reads the table itself, as the index cannot be trusted. Indexes on expressions are left out:
// the count would run a table owner's functions as the admin login.
func (r *rebuild) countDuplicates(ctx context.Context, database string, i Index) *int64 {
	if len(i.PlainColumns) == 0 || i.Exclusion {
		return nil
	}
	cols, notNull := make([]string, len(i.PlainColumns)), make([]string, len(i.PlainColumns))
	for n, c := range i.PlainColumns {
		cols[n] = dbaccess.QuoteIdent(c)
		notNull[n] = cols[n] + " IS NOT NULL"
	}
	where := " WHERE " + strings.Join(notNull, " AND ")
	if i.NullsEqual {
		where = ""
	}
	out, err := r.stoppable(ctx, database, r.o.CountTimeout, "SET enable_indexscan = off;\nSET enable_indexonlyscan = off;\nSET enable_bitmapscan = off;\n"+
		"SELECT count(*) FROM (SELECT 1 FROM ONLY "+dbaccess.QuoteIdent(i.Schema)+"."+dbaccess.QuoteIdent(i.Table)+where+
		" GROUP BY "+strings.Join(cols, ", ")+" HAVING count(*) > 1) d;\n")
	if err != nil {
		return nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// partitions looks for rows that the new order puts into another partition.
func (r *rebuild) partitions(ctx context.Context, d Database) error {
	for _, p := range d.Partitions {
		at := Problem{Database: d.Name, Schema: p.Schema, Table: p.Table}
		if !p.Plain {
			at.Kind = ProblemUnchecked
			r.problem(at)
			continue
		}
		if err := r.gate(ctx); err != nil {
			return err
		}
		out, err := r.stoppable(ctx, d.Name, r.o.IndexTimeout, "SET constraint_exclusion = off;\nSET enable_indexscan = off;\nSET enable_indexonlyscan = off;\nSET enable_bitmapscan = off;\n"+
			fmt.Sprintf(`SELECT format('SELECT EXISTS (SELECT 1 FROM ONLY %%I.%%I WHERE NOT (%%s))', n.nspname, c.relname, pg_get_partition_constraintdef(c.oid))
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.oid = %d AND c.relispartition
\gexec
`, p.OID))
		switch {
		case err != nil && !isSQL(err):
			return err
		case err != nil && r.stopped():
			return ErrStopped
		case err != nil:
			at.Kind = ProblemUnchecked
			r.problem(at)
		case strings.TrimSpace(out) == "t":
			at.Kind = ProblemPartition
			r.problem(at)
		}
	}
	return nil
}

// accept records the new version, after reading once more that no index of the plan is still the old one.
func (r *rebuild) accept(ctx context.Context, d Database) error {
	sf := serverFacts{Major: r.rep.Major, Musl: strings.HasPrefix(d.library, "musl"), Glibc: r.rep.glibc}
	now, err := readDatabase(ctx, r.s, sf, d.Name, nil)
	if err != nil {
		return err
	}
	refused := Problem{Kind: ProblemNotAccepted, Database: d.Name}
	planned := map[string]bool{}
	for _, i := range d.Indexes {
		planned[i.key()] = true
	}
	if now.library != d.library || slices.ContainsFunc(now.facts.Indexes, func(i Index) bool { return planned[i.key()] }) {
		r.problem(refused)
		return nil
	}
	name, f := dbaccess.QuoteIdent(d.Name), now.facts
	script := refreshCollationsSQL
	native := r.rep.Major >= 15 && f.Recorded != "" && f.Actual != ""
	if native && f.Recorded != f.Actual {
		script += "ALTER DATABASE " + name + " REFRESH COLLATION VERSION;\n"
	}
	unrecorded := slices.ContainsFunc(f.Indexes, func(i Index) bool { return i.StaleNull }) ||
		slices.ContainsFunc(f.Partitions, func(p Partition) bool { return p.StaleNull })
	if d.library != "" && (f.Marker != "" || !native || unrecorded) {
		script += "ALTER DATABASE " + name + " SET " + markerSetting + " TO " + dbaccess.QuoteLiteral(d.library) + ";\n"
	}
	if _, err := r.run(ctx, d.Name, r.o.CountTimeout, script); err != nil {
		if !isSQL(err) {
			return err
		}
		r.problem(refused)
		return nil
	}
	if now, err = readDatabase(ctx, r.s, sf, d.Name, nil); err != nil {
		return err
	}
	if now.State != StateOK {
		r.problem(refused)
		return nil
	}
	r.p.Accepted = append(r.p.Accepted, d.Name)
	r.tell()
	return nil
}

func describe(p Problem) string {
	table, index := p.Schema+"."+p.Table, p.Schema+"."+p.Index
	switch p.Kind {
	case ProblemDuplicates:
		rule := index
		if p.Constraint != "" {
			rule = p.Constraint
		}
		found := "rows that break the rule " + rule + " on (" + p.Columns + ")"
		if p.Groups != nil {
			found = fmt.Sprintf("%d values that occur more than once, which the rule %s on (%s) does not allow", *p.Groups, rule, p.Columns)
		}
		return "table " + table + " has " + found + ". Nothing was changed. Merge or delete the extra rows, then run the rebuild again"
	case ProblemExclusion:
		return "index " + index + " belongs to an exclusion constraint, which Postgres can only rebuild while reads and writes of " + table + " wait, also while the rebuild itself waits for its turn. Allow that and run the rebuild again"
	case ProblemLockWait:
		return "index " + index + " waited too long for another transaction. End the old transaction under Live activity, then run the rebuild again"
	case ProblemTimeLimit:
		return "index " + index + " took longer than the time limit. Raise databases.collation_index_minutes, then run the rebuild again"
	case ProblemDisk:
		return "there is not enough free disk space to rebuild " + index + ". Free some space, then run the rebuild again"
	case ProblemUnsupported:
		return "Postgres does not allow rebuilding " + index + " without blocking reads and writes. Rebuild it in a maintenance window"
	case ProblemSearchPath:
		text := "index " + index + " uses a function that names another function, table or type without its schema, so Postgres cannot find it during a rebuild (code " + p.Code +
			"). Give the function a fixed path, for example ALTER FUNCTION ... SET search_path = " + dbaccess.QuoteIdent(p.Schema) + ", then run the rebuild again"
		if p.byHand != "" {
			text += ". Or rebuild it yourself in database " + p.Database + ": " + p.byHand
		}
		return text
	case ProblemLeftover:
		return "an unfinished copy, " + index + ", could not be removed. It is not used for reads. Remove it with the next run"
	case ProblemPartition:
		return "partition " + table + " holds rows that now belong into another partition. Move them, then run the rebuild again"
	case ProblemUnchecked:
		return "partition " + table + " is split by text and could not be checked. Check that its rows are in the right partition"
	case ProblemNotAccepted:
		return "the indexes were rebuilt, but the new version could not be recorded for database " + p.Database + ". Run the check again"
	}
	if p.Code != "" {
		return "index " + index + " could not be rebuilt, Postgres answered with code " + p.Code
	}
	return "index " + index + " could not be rebuilt"
}
