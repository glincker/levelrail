// Package dbmask validates declarative masking rules and applies them to a throwaway database copy.
package dbmask

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Transforms a rule can apply to one column.
const (
	Null      = "null"
	Hash      = "hash"
	FakeEmail = "fake_email"
	FakeName  = "fake_name"
	Fixed     = "fixed"
)

const (
	defaultSchema = "public"
	maxIdentBytes = 63
	maxValueBytes = 4096
	maxRules      = 200
	rowMarker     = "levelrail_mask"
	hashLen       = 32
)

// outputLen is the length each generated transform writes, so a short column is refused up front.
var outputLen = map[string]int{Hash: hashLen, FakeEmail: 45, FakeName: 19}

// Rule masks one column. Value is used by the fixed transform only.
type Rule struct {
	Schema    string `json:"schema,omitempty"`
	Table     string `json:"table"`
	Column    string `json:"column"`
	Transform string `json:"transform"`
	Value     string `json:"value,omitempty"`
}

// Target names the column a rule covers.
func (r Rule) Target() string { return r.Schema + "." + r.Table + "." + r.Column }

// ErrInvalidRule marks a rule that is refused before it reaches a database.
var ErrInvalidRule = errors.New("dbmask: invalid rule")

// ErrUnsupportedEngine marks an engine that has no masking implementation.
var ErrUnsupportedEngine = errors.New("dbmask: masking is only available for postgres")

// SafeError carries a reason built from identifiers and fixed text only, safe to store and show.
type SafeError struct {
	Reason string
	err    error
}

func (e *SafeError) Error() string { return e.Reason }
func (e *SafeError) Unwrap() error { return e.err }

// Supported reports whether an engine can be masked.
func Supported(engine string) bool { return engine == "postgres" }

func badText(s string) bool {
	// ref: 64cecf5cdee8
	return !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0
}

// Validate normalizes the schema and refuses anything that cannot be applied safely.
func Validate(rules []Rule) ([]Rule, error) {
	bad := func(i int, why string) error { return fmt.Errorf("%w: rule %d: %s", ErrInvalidRule, i+1, why) }
	if len(rules) > maxRules {
		return nil, fmt.Errorf("%w: at most %d rules", ErrInvalidRule, maxRules)
	}
	out := make([]Rule, 0, len(rules))
	seen := map[[3]string]bool{}
	for i, r := range rules {
		if r.Schema == "" {
			r.Schema = defaultSchema
		}
		for _, id := range []string{r.Schema, r.Table, r.Column} {
			if id == "" || len(id) > maxIdentBytes || badText(id) {
				return nil, bad(i, "schema, table and column must be 1 to 63 bytes without control characters")
			}
		}
		if r.Schema == "information_schema" || strings.HasPrefix(r.Schema, "pg_") {
			return nil, bad(i, "system schemas cannot be masked")
		}
		switch r.Transform {
		case Null, Hash, FakeEmail, FakeName:
			if r.Value != "" {
				return nil, bad(i, "only the fixed transform takes a value")
			}
		case Fixed:
			if len(r.Value) > maxValueBytes || badText(r.Value) {
				return nil, bad(i, "the fixed value must be at most 4096 bytes without control characters")
			}
		default:
			return nil, bad(i, "transform must be null, hash, fake_email, fake_name or fixed")
		}
		k := [3]string{r.Schema, r.Table, r.Column}
		if seen[k] {
			return nil, bad(i, "the column already has a rule")
		}
		seen[k] = true
		out = append(out, r)
	}
	return out, nil
}

// Weakens reports whether next drops or changes any rule of prev.
func Weakens(prev, next []Rule) bool {
	have := map[Rule]bool{}
	for _, r := range next {
		have[r] = true
	}
	for _, r := range prev {
		if !have[r] {
			return true
		}
	}
	return false
}

// Executor runs a SQL script inside the database container and returns its unaligned output.
// It must stop at the first failing statement.
type Executor interface {
	SQL(ctx context.Context, containerName, script string) (string, error)
}

// Applied is what one rule changed. It never holds a value.
type Applied struct {
	Target    string `json:"target"`
	Transform string `json:"transform"`
	Rows      int64  `json:"rows"`
}

// Report lists what was masked, in rule order.
type Report []Applied

const maxSummaryBytes = 1000

// Summary is a short value free sentence for the branch record.
func (r Report) Summary() string {
	parts := make([]string, 0, len(r))
	for _, a := range r {
		parts = append(parts, fmt.Sprintf("%s (%s, %d rows)", a.Target, a.Transform, a.Rows))
	}
	s := "masked " + strings.Join(parts, ", ")
	if len(s) > maxSummaryBytes {
		var rows int64
		for _, a := range r {
			rows += a.Rows
		}
		s = fmt.Sprintf("masked %d columns, %d rows", len(r), rows)
	}
	return s
}

type column struct {
	Schema    string `json:"s"`
	Table     string `json:"t"`
	Column    string `json:"c"`
	Type      string `json:"type"`
	Len       int    `json:"len"`
	NotNull   bool   `json:"notnull"`
	Generated bool   `json:"generated"`
	Kind      string `json:"kind"`
	Always    bool   `json:"always"`
}

type matview struct {
	Schema string `json:"s"`
	Name   string `json:"t"`
}

// foreignRef is one column pair of a foreign key: Column in Schema.Table points at the Ref column.
type foreignRef struct {
	Schema    string `json:"s"`
	Table     string `json:"t"`
	Column    string `json:"c"`
	RefSchema string `json:"rs"`
	RefTable  string `json:"rt"`
	RefColumn string `json:"rc"`
}

type catalog struct {
	Columns  []column     `json:"columns"`
	Matviews []matview    `json:"matviews"`
	Refs     []foreignRef `json:"refs"`
}

// checkRefs refuses a rule on a referenced column unless every referencing column gets the same rule.
// Triggers are off while masking, so a key would otherwise keep the original value or point nowhere.
func checkRefs(rules []Rule, refs []foreignRef) error {
	byCol := map[[3]string]Rule{}
	for _, r := range rules {
		byCol[[3]string{r.Schema, r.Table, r.Column}] = r
	}
	for _, f := range refs {
		r, ok := byCol[[3]string{f.RefSchema, f.RefTable, f.RefColumn}]
		if !ok {
			continue
		}
		o, ok := byCol[[3]string{f.Schema, f.Table, f.Column}]
		if !ok || o.Transform != r.Transform || o.Value != r.Value {
			return &SafeError{Reason: "rule " + r.Target() + ": the column is referenced by " + f.Schema + "." + f.Table + "." + f.Column + ", which needs the same rule"}
		}
	}
	return nil
}

// catalogSQL is static: rule identifiers are matched in Go and never reach this query.
const catalogSQL = `SELECT json_build_object('columns', COALESCE((SELECT json_agg(json_build_object(
 's', n.nspname, 't', c.relname, 'c', a.attname, 'type', t.typname,
 'len', CASE WHEN t.typname IN ('varchar','bpchar') AND a.atttypmod > 4 THEN a.atttypmod - 4 ELSE 0 END,
 'notnull', a.attnotnull, 'generated', COALESCE(to_jsonb(a)->>'attgenerated', '') <> '', 'kind', c.relkind,
 'always', EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = c.oid AND NOT g.tgisinternal AND g.tgenabled IN ('A','R'))))
 FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_type t ON t.oid = a.atttypid
 WHERE a.attnum > 0 AND NOT a.attisdropped AND c.relkind IN ('r','p') AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'), '[]'::json),
 'matviews', COALESCE((SELECT json_agg(json_build_object('s', n.nspname, 't', c.relname) ORDER BY c.oid)
 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind = 'm' AND c.relispopulated), '[]'::json),
 'refs', COALESCE((SELECT json_agg(json_build_object('s', n.nspname, 't', c.relname, 'c', a.attname, 'rs', fn.nspname, 'rt', fc.relname, 'rc', fa.attname))
 FROM pg_constraint k CROSS JOIN LATERAL unnest(k.conkey, k.confkey) AS p(own, ref)
 JOIN pg_class c ON c.oid = k.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = p.own
 JOIN pg_class fc ON fc.oid = k.confrelid JOIN pg_namespace fn ON fn.oid = fc.relnamespace JOIN pg_attribute fa ON fa.attrelid = fc.oid AND fa.attnum = p.ref
 WHERE k.contype = 'f'), '[]'::json));`

// columnName is unambiguous: a part that holds a dot or a quote is written as a quoted identifier.
func columnName(parts ...string) string {
	if strings.ContainsAny(strings.Join(parts, ""), `."`) {
		for i, p := range parts {
			parts[i] = ident(p)
		}
	}
	return strings.Join(parts, ".")
}

// Columns lists the table columns of the database in containerName. It only reads the catalog, so it is safe on a source.
func Columns(ctx context.Context, ex Executor, containerName string) ([]string, error) {
	out, err := ex.SQL(ctx, containerName, catalogSQL)
	if err != nil {
		return nil, fmt.Errorf("dbmask: read columns: %w", err)
	}
	var cat catalog
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cat); err != nil {
		return nil, fmt.Errorf("dbmask: read columns: %w", err)
	}
	if cat.Columns == nil {
		return nil, errors.New("dbmask: read columns: the catalog has no column list")
	}
	names := make([]string, 0, len(cat.Columns))
	for _, c := range cat.Columns {
		names = append(names, columnName(c.Schema, c.Table, c.Column))
	}
	slices.Sort(names)
	return names, nil
}

// Uncovered returns the columns that are neither known nor masked by a rule.
func Uncovered(columns, known []string, rules []Rule) []string {
	covered := make(map[string]bool, len(known)+len(rules))
	for _, name := range known {
		covered[name] = true
	}
	for _, r := range rules {
		covered[columnName(r.Schema, r.Table, r.Column)] = true
	}
	var out []string
	for _, name := range columns {
		if !covered[name] {
			out = append(out, name)
		}
	}
	return out
}

func check(rules []Rule, cols []column) error {
	tables := map[[2]string]bool{}
	byName := map[[3]string]column{}
	for _, c := range cols {
		tables[[2]string{c.Schema, c.Table}] = true
		byName[[3]string{c.Schema, c.Table, c.Column}] = c
	}
	for _, r := range rules {
		refuse := func(why string) error { return &SafeError{Reason: "rule " + r.Target() + ": " + why} }
		if !tables[[2]string{r.Schema, r.Table}] {
			return refuse("table not found")
		}
		c, ok := byName[[3]string{r.Schema, r.Table, r.Column}]
		if !ok {
			return refuse("column not found")
		}
		if c.Generated {
			return refuse("generated columns cannot be masked")
		}
		if c.Always {
			return refuse("the table has an always firing trigger that could copy the original values")
		}
		if r.Transform == Null && c.NotNull {
			return refuse("the column does not allow null")
		}
		if n, ok := outputLen[r.Transform]; ok {
			switch c.Type {
			case "text", "varchar", "bpchar", "citext":
			default:
				return refuse("the " + r.Transform + " transform needs a text column")
			}
			if c.Len > 0 && c.Len < n {
				return refuse("the column is too short for " + r.Transform)
			}
		}
	}
	return nil
}

func ident(s string) string   { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func expression(r Rule, salt string) string {
	col := ident(r.Column)
	digest := fmt.Sprintf("left(encode(sha256(convert_to(%s || %s::text, 'UTF8')), 'hex'), %%d)", literal(salt), col)
	keepNull := func(e string) string { return "CASE WHEN " + col + " IS NULL THEN NULL ELSE " + e + " END" }
	switch r.Transform {
	case Hash:
		return keepNull(fmt.Sprintf(digest, hashLen))
	case FakeEmail:
		return keepNull("'user-' || " + fmt.Sprintf(digest, 24) + " || '@example.invalid'")
	case FakeName:
		return keepNull("'Person ' || " + fmt.Sprintf(digest, 12))
	case Fixed:
		return literal(r.Value)
	}
	return "NULL"
}

// script masks in one transaction, then rewrites the touched tables so old row versions and planner
// samples of the originals do not stay in the data files.
func script(rules []Rule, salt string, views []matview) string {
	var b strings.Builder
	b.WriteString("SET standard_conforming_strings = on;\nSET client_min_messages = warning;\nSET log_statement = 'none';\nSET log_min_duration_statement = -1;\nSET log_min_error_statement = panic;\n")
	b.WriteString("BEGIN;\nSET LOCAL session_replication_role = replica;\n")
	for i, r := range rules {
		fmt.Fprintf(&b, "WITH u AS (UPDATE %s.%s SET %s = %s RETURNING 1) SELECT '%s|%d|' || count(*) FROM u;\n",
			ident(r.Schema), ident(r.Table), ident(r.Column), expression(r, salt), rowMarker, i)
	}
	for _, v := range views {
		fmt.Fprintf(&b, "REFRESH MATERIALIZED VIEW %s.%s;\n", ident(v.Schema), ident(v.Name))
	}
	b.WriteString("COMMIT;\n")
	done := map[string]bool{}
	for _, r := range rules {
		t := ident(r.Schema) + "." + ident(r.Table)
		if !done[t] {
			done[t] = true
			fmt.Fprintf(&b, "VACUUM (FULL, ANALYZE) %s;\n", t)
		}
	}
	b.WriteString("CHECKPOINT;\n")
	return b.String()
}

// Apply masks the database in containerName. The caller must keep that copy unreachable until Apply
// returns nil and must destroy it on any error. It must never be pointed at a source database.
func Apply(ctx context.Context, ex Executor, engine, containerName string, rules []Rule) (Report, error) {
	if !Supported(engine) {
		return nil, &SafeError{Reason: "masking is not available for " + engine, err: ErrUnsupportedEngine}
	}
	rules, err := Validate(rules)
	if err == nil && len(rules) == 0 {
		err = fmt.Errorf("%w: no rules", ErrInvalidRule)
	}
	if err != nil {
		return nil, &SafeError{Reason: "the masking rules are missing or invalid", err: err}
	}
	if ex == nil {
		return nil, &SafeError{Reason: "masking is not configured on this control plane"}
	}
	out, err := ex.SQL(ctx, containerName, catalogSQL)
	if err != nil {
		return nil, &SafeError{Reason: "could not read the schema of the copy", err: err}
	}
	var cat catalog
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &cat); err != nil {
		return nil, &SafeError{Reason: "could not read the schema of the copy", err: err}
	}
	if err := check(rules, cat.Columns); err != nil {
		return nil, err
	}
	if err := checkRefs(rules, cat.Refs); err != nil {
		return nil, err
	}
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return nil, &SafeError{Reason: "could not create a masking salt", err: err}
	}
	out, err = ex.SQL(ctx, containerName, script(rules, hex.EncodeToString(salt), cat.Matviews))
	if err != nil {
		// Engine text can quote row values, so only the fixed reason is exposed.
		return nil, &SafeError{Reason: "the database refused a masking statement (check value types, lengths and unique constraints)", err: err}
	}
	return parseReport(rules, out)
}

func parseReport(rules []Rule, out string) (Report, error) {
	rows := map[int]int64{}
	for _, line := range strings.Split(out, "\n") {
		p := strings.Split(strings.TrimSpace(line), "|")
		if len(p) != 3 || p[0] != rowMarker {
			continue
		}
		i, ierr := strconv.Atoi(p[1])
		n, nerr := strconv.ParseInt(p[2], 10, 64)
		if ierr == nil && nerr == nil {
			rows[i] = n
		}
	}
	rep := make(Report, 0, len(rules))
	for i, r := range rules {
		n, ok := rows[i]
		if !ok {
			return nil, &SafeError{Reason: "rule " + r.Target() + ": the database did not confirm it ran"}
		}
		rep = append(rep, Applied{Target: r.Target(), Transform: r.Transform, Rows: n})
	}
	return rep, nil
}
