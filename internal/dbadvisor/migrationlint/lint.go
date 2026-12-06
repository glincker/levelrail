// Package migrationlint finds SQL that destroys data or locks a table, from the text alone.
// It never connects to a database and never executes anything, so it cannot know table sizes.
package migrationlint

import (
	"errors"
	"fmt"
	"strings"
)

// Dialects the lint understands.
const (
	DialectPostgres = "postgres"
	DialectMySQL    = "mysql"
)

// Severities: critical destroys data or fails outright, warn blocks traffic on a large table.
const (
	SeverityWarn     = "warn"
	SeverityCritical = "critical"
)

// Finding kinds.
const (
	KindDropTable        = "drop_table"
	KindDropDatabase     = "drop_database"
	KindDropColumn       = "drop_column"
	KindDropPartition    = "drop_partition"
	KindTruncate         = "truncate"
	KindDeleteNoWhere    = "delete_without_where"
	KindUpdateNoWhere    = "update_without_where"
	KindIndexBlocking    = "index_not_concurrent"
	KindConcurrentInTx   = "concurrently_in_transaction"
	KindNotNullNoDefault = "not_null_without_default"
	KindSetNotNull       = "set_not_null"
	KindTypeChange       = "column_type_change"
	KindTableRewrite     = "table_rewrite"
	KindConstraintLock   = "constraint_validation_lock"
	KindUnparsed         = "unparsed"
)

// ErrUnknownDialect reports a dialect other than postgres or mysql.
var ErrUnknownDialect = errors.New("dialect must be postgres or mysql")

// Finding is one risky statement with the safer form to use instead.
type Finding struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Object   string `json:"object,omitempty"`
	// Statement is the start of the statement with every string literal replaced.
	Statement string `json:"statement,omitempty"`
	Message   string `json:"message"`
	Safer     string `json:"safer"`
}

// NormalizeDialect maps aliases onto a supported dialect, empty meaning Postgres.
func NormalizeDialect(d string) (string, error) {
	// ref: e7bdb65de374
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "", "postgres", "postgresql":
		return DialectPostgres, nil
	case "mysql", "mariadb":
		return DialectMySQL, nil
	}
	return "", ErrUnknownDialect
}

type linter struct {
	dialect   string
	created   map[string]bool
	inTx      bool
	st        statement
	snip      string
	findings  []Finding
	max       int
	truncated bool
}

// Result is the findings of one script. Truncated means the cap was reached and checking stopped.
type Result struct {
	Findings  []Finding
	Truncated bool
}

// Lint checks one SQL script in statement order and stops after maxFindings; 0 means no cap.
func Lint(sql, dialect string, maxFindings int) (Result, error) {
	d, err := NormalizeDialect(dialect)
	if err != nil {
		return Result{}, err
	}
	l := &linter{dialect: d, created: map[string]bool{}, findings: []Finding{}, max: maxFindings}
	lx := lex(sql, d, func(st statement) bool {
		l.st, l.snip = st, ""
		if st.overflow {
			l.tooLong()
		} else {
			l.statement(st.toks)
		}
		return !l.truncated
	})
	if lx.copyOpen > 0 {
		l.st, l.snip = statement{}, ""
		l.add(KindUnparsed, SeverityWarn, "", lx.copyOpen,
			"COPY FROM stdin has no \\. terminator line, so its data could not be told apart from SQL.",
			"End the data with a line holding only \\. , or load it with a separate command.")
	}
	if lx.unterminated > 0 {
		l.st, l.snip = statement{}, ""
		l.add(KindUnparsed, SeverityWarn, "", lx.unterminated,
			"A comment or quoted string is never closed, so the rest of the script was not checked.",
			"Close the comment or quote and run the check again.")
	}
	return Result{Findings: l.findings, Truncated: l.truncated}, nil
}

// tooLong reports an oversized statement that could have been risky; plain inserts and selects pass.
func (l *linter) tooLong() {
	switch (&cursor{toks: l.st.toks}).word(0) {
	case "alter", "drop", "truncate", "delete", "update", "with", "create":
		l.add(KindUnparsed, SeverityWarn, "", l.st.line,
			"This statement is too long to check.", "Split it into smaller statements and run the check again.")
	}
}

func (l *linter) add(kind, severity, object string, line int, message, safer string) {
	if l.max > 0 && len(l.findings) >= l.max {
		l.truncated = true
		return
	}
	if l.snip == "" {
		l.snip = snippet(l.st.toks)
	}
	l.findings = append(l.findings, Finding{
		Kind: kind, Severity: severity, Line: line, Object: object,
		Statement: l.snip, Message: message, Safer: safer,
	})
}

const (
	snippetMax = 160
	// nameMax bounds an object name copied into findings.
	nameMax = 200
)

func snippet(toks []token) string {
	var b strings.Builder
	prev := ""
	for i, t := range toks {
		if i > snippetMax {
			break
		}
		v := t.val
		if t.kind == tokString {
			v = "'...'"
		}
		if b.Len() > 0 && v != "," && v != ")" && v != "." && v != "(" && prev != "(" && prev != "." {
			b.WriteByte(' ')
		}
		b.WriteString(v)
		prev = v
		if b.Len() > snippetMax {
			return strings.ToValidUTF8(b.String()[:snippetMax], "") + "..."
		}
	}
	return b.String()
}

// cursor reads tokens; only unquoted words match keywords.
type cursor struct {
	toks []token
	i    int
}

func (c *cursor) word(off int) string {
	if j := c.i + off; j < len(c.toks) && (c.toks[j].kind == tokWord || c.toks[j].kind == tokPunct) {
		return c.toks[j].val
	}
	return ""
}

// eat consumes the words if they come next, all or nothing.
func (c *cursor) eat(words ...string) bool {
	for off, w := range words {
		if c.word(off) != w {
			return false
		}
	}
	c.i += len(words)
	return true
}

func (c *cursor) skip(words ...string) {
	for _, w := range words {
		c.eat(w)
	}
}

// name consumes a possibly schema qualified identifier.
func (c *cursor) name() string {
	var parts []string
	for c.i < len(c.toks) {
		t := c.toks[c.i]
		if t.kind != tokWord && t.kind != tokIdent {
			break
		}
		parts = append(parts, t.val)
		c.i++
		if !c.eat(".") {
			break
		}
	}
	joined := strings.Join(parts, ".")
	if len(joined) > nameMax {
		return strings.ToValidUTF8(joined[:nameMax], "") + "..."
	}
	return joined
}

// splitTop splits on commas outside parentheses.
func splitTop(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		if t.kind != tokPunct {
			continue
		}
		switch t.val {
		case "(":
			depth++
		case ")":
			depth--
		case ",":
			if depth == 0 {
				out = append(out, toks[start:i])
				start = i + 1
			}
		}
	}
	return append(out, toks[start:])
}

// topWords returns the unquoted words outside parentheses.
func topWords(toks []token) []string {
	var out []string
	depth := 0
	for _, t := range toks {
		switch {
		case t.kind == tokPunct && t.val == "(":
			depth++
		case t.kind == tokPunct && t.val == ")":
			depth--
		case t.kind == tokWord && depth == 0:
			out = append(out, t.val)
		}
	}
	return out
}

func hasSeq(words []string, seq ...string) bool {
	for i := 0; i+len(seq) <= len(words); i++ {
		match := true
		for j, w := range seq {
			if words[i+j] != w {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func (l *linter) statement(toks []token) {
	c := &cursor{toks: toks}
	if !startsAsSQL(toks) {
		l.add(KindUnparsed, SeverityWarn, "", l.st.line,
			"This statement does not start with a SQL keyword (a shell variable or encoded text), so it was not checked.",
			"Write the SQL out literally, or lint the file it comes from.")
		return
	}
	switch c.word(0) {
	case "begin", "start":
		l.inTx = true
	case "commit", "rollback", "end":
		l.inTx = false
	case "create":
		l.create(c)
	case "drop":
		l.drop(c)
	case "alter":
		l.alter(c)
	case "truncate":
		l.truncate(c)
	case "delete", "update":
		l.dml(toks, 0)
	case "with":
		l.with(toks)
	case "reindex":
		l.reindex(toks)
	case "vacuum":
		if hasWord(toks, "full") {
			l.add(KindTableRewrite, SeverityWarn, "", l.st.line,
				"VACUUM FULL rewrites the table under an exclusive lock, blocking reads and writes.",
				"Use plain VACUUM, or rebuild online with pg_repack.")
		}
	}
}

// startsAsSQL accepts a leading keyword, or a parenthesised query.
func startsAsSQL(toks []token) bool {
	for i, t := range toks {
		if t.kind == tokPunct && t.val == "(" && i < len(toks)-1 {
			continue
		}
		return t.kind == tokWord
	}
	return false
}

func hasWord(toks []token, w string) bool {
	for _, t := range toks {
		if t.kind == tokWord && t.val == w {
			return true
		}
	}
	return false
}

func (l *linter) create(c *cursor) {
	c.i = 1
	c.eat("or", "replace")
	c.skip("global", "local", "temporary", "temp", "unlogged")
	if c.eat("table") {
		// IF NOT EXISTS may hit an existing table, so it earns no exemption.
		if !c.eat("if", "not", "exists") {
			l.created[c.name()] = true
		}
		return
	}
	c.eat("unique")
	c.skip("fulltext", "spatial")
	if !c.eat("index") || l.dialect != DialectPostgres {
		return
	}
	concurrent := c.eat("concurrently")
	c.eat("if", "not", "exists")
	index := ""
	if c.word(0) != "on" {
		index = c.name()
	}
	if !c.eat("on") {
		return
	}
	c.eat("only")
	table := c.name()
	switch {
	case concurrent && l.inTx:
		l.add(KindConcurrentInTx, SeverityCritical, table, l.st.line,
			"CREATE INDEX CONCURRENTLY fails inside a transaction block.",
			"Run it outside BEGIN and COMMIT, and turn off the migration tool's transaction for this file.")
	case !concurrent && !l.created[table]:
		l.add(KindIndexBlocking, SeverityWarn, table, l.st.line,
			"Building an index without CONCURRENTLY blocks writes to the table until it finishes.",
			"CREATE INDEX CONCURRENTLY "+orDefault(index, "name")+" ON "+table+" (...); outside a transaction.")
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (l *linter) drop(c *cursor) {
	c.i = 1
	c.eat("temporary")
	switch {
	case c.eat("table"), c.eat("foreign", "table"):
		c.eat("if", "exists")
		for _, part := range splitTop(c.toks[c.i:]) {
			table := (&cursor{toks: part}).name()
			if table == "" || l.created[table] {
				continue
			}
			l.add(KindDropTable, SeverityCritical, table, l.st.line,
				"DROP TABLE permanently deletes the table and its rows.",
				"Stop using the table in one release, rename it, and drop it in a later release after a backup.")
		}
	case c.eat("database"), c.eat("schema"):
		kind := c.toks[c.i-1].val
		c.eat("if", "exists")
		object := c.name()
		l.add(KindDropDatabase, SeverityCritical, object, l.st.line,
			"DROP "+strings.ToUpper(kind)+" permanently deletes everything inside it.",
			"Take a backup, confirm nothing reads it, and run this by hand rather than in a deploy.")
	case c.eat("index"):
		if l.dialect != DialectPostgres || c.eat("concurrently") {
			return
		}
		c.eat("if", "exists")
		index := c.name()
		l.add(KindIndexBlocking, SeverityWarn, index, l.st.line,
			"DROP INDEX without CONCURRENTLY takes an exclusive lock on the table.",
			"DROP INDEX CONCURRENTLY "+orDefault(index, "name")+"; outside a transaction.")
	}
}

func (l *linter) reindex(toks []token) {
	if l.dialect != DialectPostgres || hasWord(toks, "concurrently") {
		return
	}
	l.add(KindIndexBlocking, SeverityWarn, "", l.st.line,
		"REINDEX without CONCURRENTLY blocks writes while the index is rebuilt.",
		"Use REINDEX ... CONCURRENTLY (Postgres 12 or newer).")
}

func (l *linter) truncate(c *cursor) {
	c.i = 1
	c.eat("table")
	c.eat("only")
	for _, part := range splitTop(c.toks[c.i:]) {
		pc := &cursor{toks: part}
		pc.eat("only")
		table := pc.name()
		if table == "" || l.created[table] {
			continue
		}
		l.add(KindTruncate, SeverityCritical, table, l.st.line,
			"TRUNCATE deletes every row and takes an exclusive lock.",
			"Delete only the rows you mean with a WHERE clause, in batches, after a backup.")
	}
}

// with checks the main statement and each direct CTE body.
func (l *linter) with(toks []token) {
	depth, mainSeen := 0, false
	for i, t := range toks {
		switch {
		case t.kind == tokPunct && t.val == "(":
			depth++
			if depth == 1 && i > 0 && (toks[i-1].val == "as" || toks[i-1].val == "materialized") && i+1 < len(toks) {
				if v := toks[i+1].val; toks[i+1].kind == tokWord && (v == "delete" || v == "update") {
					l.dml(toks, i+1)
				}
			}
		case t.kind == tokPunct && t.val == ")":
			depth--
		case depth == 0 && !mainSeen && t.kind == tokWord:
			switch t.val {
			case "delete", "update":
				mainSeen = true
				l.dml(toks, i)
			case "select", "insert", "merge":
				mainSeen = true
			}
		}
	}
}

// dml flags a DELETE or UPDATE starting at toks[start] that has no WHERE at its own depth.
func (l *linter) dml(toks []token, start int) {
	c := &cursor{toks: toks, i: start}
	verb := c.word(0)
	c.i++
	c.skip("low_priority", "quick", "ignore")
	if verb == "delete" && !c.eat("from") {
		return
	}
	c.eat("only")
	table := c.name()
	depth := 0
	for i := c.i; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t.kind == tokPunct && t.val == "(":
			depth++
		case t.kind == tokPunct && t.val == ")":
			depth--
		case depth == 0 && t.kind == tokWord && t.val == "where":
			return
		}
		if depth < 0 {
			break
		}
	}
	if table == "" || l.created[table] {
		return
	}
	line := toks[start].line
	if verb == "delete" {
		l.add(KindDeleteNoWhere, SeverityCritical, table, line,
			"DELETE without WHERE removes every row.",
			"Add a WHERE clause and delete in batches. If every row really must go, take a backup first.")
		return
	}
	l.add(KindUpdateNoWhere, SeverityCritical, table, line,
		"UPDATE without WHERE overwrites every row and holds row locks until commit.",
		"Add a WHERE clause and backfill in small batches, committing between them.")
}

func (l *linter) alter(c *cursor) {
	c.i = 1
	c.skip("online", "ignore")
	if !c.eat("table") {
		return
	}
	c.eat("if", "exists")
	c.eat("only")
	table := c.name()
	c.eat("*")
	if table == "" {
		return
	}
	for _, action := range splitTop(c.toks[c.i:]) {
		if len(action) == 0 {
			continue
		}
		a := &cursor{toks: action}
		switch {
		case a.eat("drop"):
			l.alterDrop(a, table)
		case l.created[table]:
		case a.eat("add"):
			l.alterAdd(a, table)
		case a.eat("alter"):
			l.alterColumn(a, table)
		case l.dialect == DialectMySQL && (a.eat("modify") || a.eat("change")):
			a.eat("column")
			l.typeChange(table, a.name(), action[0].line)
		}
	}
}

func (l *linter) alterDrop(a *cursor, table string) {
	if l.created[table] {
		return
	}
	switch a.word(0) {
	case "constraint", "index", "key", "foreign", "primary", "check", "default", "not":
		return
	case "partition":
		l.add(KindDropPartition, SeverityCritical, table, l.st.line,
			"Dropping a partition deletes its rows.",
			"Detach the partition first, back it up, and drop it in a later release.")
		return
	}
	a.eat("column")
	a.eat("if", "exists")
	column := a.name()
	if column == "" {
		return
	}
	l.add(KindDropColumn, SeverityCritical, table+"."+column, l.st.line,
		"DROP COLUMN destroys the column's data and breaks the release still running during the deploy.",
		"Ship code that no longer reads or writes the column, then drop it in a later release after a backup.")
}

var volatileDefaults = map[string]bool{
	"random": true, "gen_random_uuid": true, "uuid_generate_v4": true, "clock_timestamp": true, "timeofday": true, "nextval": true,
}

func (l *linter) alterAdd(a *cursor, table string) {
	words := topWords(a.toks[a.i:])
	switch a.word(0) {
	case "constraint", "foreign", "check", "unique", "primary", "exclude":
		l.addConstraint(words, table)
		return
	case "index", "key", "fulltext", "spatial", "partition":
		return
	}
	a.eat("column")
	a.eat("if", "not", "exists")
	column := a.name()
	if column == "" {
		return
	}
	object := table + "." + column
	words = topWords(a.toks[a.i:])
	serial := len(words) > 0 && strings.HasSuffix(words[0], "serial")
	generated := hasSeq(words, "generated") || serial || hasSeq(words, "auto_increment")
	notNull := false
	for i := 0; i+1 < len(words); i++ {
		if words[i] == "not" && words[i+1] == "null" && (i == 0 || words[i-1] != "is") {
			notNull = true
		}
	}
	if notNull && !generated && !hasSeq(words, "default") {
		l.add(KindNotNullNoDefault, SeverityCritical, object, l.st.line,
			"Adding a NOT NULL column without a DEFAULT fails on a table that has rows, and breaks inserts from the running release.",
			"Add it with a constant DEFAULT, or add it nullable, backfill in batches, then set NOT NULL.")
	}
	if l.dialect != DialectPostgres {
		return
	}
	volatile := false
	if hasSeq(words, "default") {
		for _, t := range a.toks[a.i:] {
			volatile = volatile || (t.kind == tokWord && volatileDefaults[t.val])
		}
	}
	if volatile || serial || hasSeq(words, "stored") {
		l.add(KindTableRewrite, SeverityWarn, object, l.st.line,
			"A volatile default, serial or stored generated column rewrites the whole table under an exclusive lock.",
			"Add the column nullable without a default, set the default separately, then backfill in batches.")
	}
}

func (l *linter) addConstraint(words []string, table string) {
	if l.dialect != DialectPostgres {
		return
	}
	switch {
	case hasSeq(words, "foreign", "key") || hasSeq(words, "check"):
		if !hasSeq(words, "not", "valid") {
			l.add(KindConstraintLock, SeverityWarn, table, l.st.line,
				"Adding a foreign key or check constraint scans the table while blocking writes.",
				"Add it with NOT VALID, then run ALTER TABLE "+table+" VALIDATE CONSTRAINT name; separately.")
		}
	case hasSeq(words, "unique") || hasSeq(words, "primary", "key") || hasSeq(words, "exclude"):
		if !hasSeq(words, "using", "index") {
			l.add(KindConstraintLock, SeverityWarn, table, l.st.line,
				"Adding a unique or primary key constraint builds its index under an exclusive lock.",
				"CREATE UNIQUE INDEX CONCURRENTLY first, then ADD CONSTRAINT ... USING INDEX.")
		}
	}
}

func (l *linter) alterColumn(a *cursor, table string) {
	switch a.word(0) {
	case "constraint", "index":
		return
	}
	a.eat("column")
	column := a.name()
	if column == "" {
		return
	}
	switch {
	case a.eat("type"), a.eat("set", "data", "type"):
		l.typeChange(table, column, l.st.line)
	case a.eat("set", "not", "null"):
		l.add(KindSetNotNull, SeverityWarn, table+"."+column, l.st.line,
			"SET NOT NULL scans the whole table under an exclusive lock and fails if a NULL exists.",
			fmt.Sprintf("ADD CONSTRAINT c CHECK (%s IS NOT NULL) NOT VALID, VALIDATE CONSTRAINT c, then SET NOT NULL (Postgres 12 or newer skips the scan).", column))
	}
}

func (l *linter) typeChange(table, column string, line int) {
	l.add(KindTypeChange, SeverityWarn, table+"."+column, line,
		"Changing a column type can rewrite the whole table and its indexes while blocking traffic, and can lose data.",
		"Add a new column, write to both, backfill in batches, switch reads, then drop the old column later.")
}
