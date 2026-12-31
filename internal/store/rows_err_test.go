package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	errCutOff     = errors.New("read cut off")
	errQueryFails = errors.New("query failed")
)

// cutDB answers every query with one row and then errCutOff, or fails it with
// queryErr, and counts the writes and commits that follow.
type cutDB struct {
	cols     int
	queryErr error
	noRows   bool // cut off before the first row
	writes   int
	commits  int
}

func (c *cutDB) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c *cutDB) Driver() driver.Driver                        { return nil }
func (c *cutDB) Prepare(string) (driver.Stmt, error)          { return nil, errors.New("not used") }
func (c *cutDB) Close() error                                 { return nil }
func (c *cutDB) Begin() (driver.Tx, error)                    { return c, nil }
func (c *cutDB) Commit() error                                { c.commits++; return nil }
func (c *cutDB) Rollback() error                              { return nil }

func (c *cutDB) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	if c.queryErr != nil {
		return nil, c.queryErr
	}
	return &cutRows{cols: c.cols, sent: c.noRows}, nil
}

func (c *cutDB) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.writes++
	return driver.RowsAffected(1), nil
}

type cutRows struct {
	cols int
	sent bool
}

func (r *cutRows) Columns() []string { return make([]string, r.cols) }
func (r *cutRows) Close() error      { return nil }

func (r *cutRows) Next(dest []driver.Value) error {
	if r.sent {
		return errCutOff
	}
	r.sent = true
	for i := range dest {
		dest[i] = "1"
	}
	return nil
}

func TestCutOffReadFailsBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	inTx := func(fn func(*sql.Tx) error) func(*sql.DB) error {
		return func(db *sql.DB) error {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback() }()
			return fn(tx)
		}
	}
	cases := []struct {
		name string
		cols int
		run  func(*sql.DB) error
	}{
		{"recently deleted apps", 1, func(db *sql.DB) error {
			_, err := (&DB{DB: db}).PurgeRecentlyDeleted(ctx, time.Now())
			return err
		}},
		{"expired database secrets", 1, inTx(func(tx *sql.Tx) error {
			return purgeExpiredDatabaseSecrets(ctx, tx, "2026-01-01T00:00:00Z")
		})},
		{"token purge", 2, func(db *sql.DB) error {
			_, err := (&DB{DB: db}).PurgeInactiveAPITokens(ctx, TokenPurgeRevoked, time.Now(), 10, false)
			return err
		}},
		{"group members", 4, inTx(func(tx *sql.Tx) error { return pruneStaleMembers(ctx, tx, "p") })},
		{"group order", 1, inTx(func(tx *sql.Tx) error { return renumberGroups(ctx, tx, "p", "", 0) })},
	}
	for _, tc := range cases {
		for _, want := range []error{errCutOff, errQueryFails} {
			t.Run(tc.name+"/"+want.Error(), func(t *testing.T) {
				fake := &cutDB{cols: tc.cols}
				if errors.Is(want, errQueryFails) {
					fake.queryErr = want
				}
				db := sql.OpenDB(fake)
				defer func() { _ = db.Close() }()
				if err := tc.run(db); !errors.Is(err, want) {
					t.Fatalf("error = %v, want %v", err, want)
				}
				// pruneStaleMembers deletes by subquery before its read; the failed tx rolls that back.
				if tc.name != "group members" && fake.writes != 0 {
					t.Errorf("writes = %d, want 0", fake.writes)
				}
				if fake.commits != 0 {
					t.Errorf("commits = %d, want 0", fake.commits)
				}
			})
		}
	}
}

func TestCutOffMaskingRulesetReadIsNotNoRules(t *testing.T) {
	db := sql.OpenDB(&cutDB{cols: 5, noRows: true})
	defer func() { _ = db.Close() }()
	_, _, found, err := (&DB{DB: db}).GetLatestMaskingRuleset(context.Background(), "d")
	if !errors.Is(err, errCutOff) || found {
		t.Fatalf("found = %v, error = %v, want %v", found, err, errCutOff)
	}
}

// identCall returns the identifier in x.method() or fn(x), else "".
func identCall(n ast.Node, method, fn string) string {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return ""
	}
	var x ast.Expr
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		if f.Sel.Name == method {
			x = f.X
		}
	case *ast.Ident:
		if f.Name == fn && len(call.Args) == 1 {
			x = call.Args[0]
		}
	}
	if id, ok := x.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

type rowsUse struct {
	id        string
	pos       token.Pos
	checkFrom token.Pos
}

// rowsUseOf reports a for or if statement whose condition calls x.Next().
func rowsUseOf(n ast.Node) (rowsUse, bool) {
	var cond ast.Expr
	var checkFrom token.Pos
	switch s := n.(type) {
	case *ast.ForStmt:
		cond, checkFrom = s.Cond, s.End()
	case *ast.IfStmt:
		cond, checkFrom = s.Cond, s.Body.End()
		// A negated read may check inside its own body.
		if not, ok := s.Cond.(*ast.UnaryExpr); ok && not.Op == token.NOT {
			checkFrom = s.Cond.End()
		}
	}
	if cond == nil {
		return rowsUse{}, false
	}
	id := ""
	ast.Inspect(cond, func(c ast.Node) bool {
		if got := identCall(c, "Next", ""); got != "" {
			id = got
		}
		return true
	})
	return rowsUse{id: id, pos: n.Pos(), checkFrom: checkFrom}, id != ""
}

// Every rows.Next read must be followed by rows.Err or closeRows before the next read, since Close drops the error.
func TestRowsLoopsCheckErr(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("list package files: %v (%d files)", err, len(files))
	}
	fset := token.NewFileSet()
	reads := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			checks := map[string][]token.Pos{}
			var uses []rowsUse
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if id := identCall(n, "Err", "closeRows"); id != "" {
					checks[id] = append(checks[id], n.Pos())
				}
				if u, ok := rowsUseOf(n); ok {
					uses = append(uses, u)
				}
				return true
			})
			for i, u := range uses {
				reads++
				limit := fd.End()
				for _, next := range uses[i+1:] {
					if next.id == u.id && next.pos >= u.checkFrom {
						limit = next.pos
						break
					}
				}
				checked := slices.ContainsFunc(checks[u.id], func(p token.Pos) bool { return p >= u.checkFrom && p < limit })
				if !checked {
					t.Errorf("%s: %s.Next() has no %s.Err() or closeRows(%s) before the next read", fset.Position(u.pos), u.id, u.id, u.id)
				}
			}
		}
	}
	if reads == 0 {
		t.Fatal("found no rows reads, the check is not looking at anything")
	}
}
