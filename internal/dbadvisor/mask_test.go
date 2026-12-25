package dbadvisor

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/secretmask"
)

func TestCleanSQLHidesEveryLiteral(t *testing.T) {
	const pg, my, maria = dbviewer.DialectPostgres, dbviewer.DialectMySQL, dbviewer.DialectMariaDB
	cases := []struct {
		name    string
		dialect dbviewer.Dialect
		in      string
		want    string
	}{
		{"cut after a backslash", pg, `SELECT E'topsecret\`, "SELECT E ?"},
		{"cut after a backslash mysql", my, `SELECT 'topsecret\`, "SELECT ?"},
		{"apostrophe in line comment", pg, "SELECT 1 -- don't\n, 'topsecret'", "SELECT ? , '?'"},
		{"apostrophe in line comment mysql", my, "SELECT a # don't\n, 'topsecret'", "SELECT a , '?'"},
		{"double dash without space mysql", my, "SELECT a--1, 'topsecret'", "SELECT a--?, '?'"},
		{"apostrophe in block comment", my, "SELECT /* don't */ 'topsecret'", "SELECT '?'"},
		{"nested comments", pg, "SELECT /* a /* it's */ b' */ 'topsecret'", "SELECT '?'"},
		{"comments do not nest mysql", my, "SELECT /* a /* b */ 'topsecret'", "SELECT '?'"},
		{"open comment", pg, "SELECT a /* topsecret", "SELECT a ?"},
		{"version comment", my, "SELECT /*! '*/' */ topsecret", "SELECT ?"},
		{"version comment mariadb", maria, "SELECT /*M! '*/' */ topsecret", "SELECT ?"},
		{"literal ends in backslash", pg, `SELECT 'C:\', 'topsecret'`, "SELECT ?"},
		{"literal ends in backslash mysql", my, `SELECT 'C:\', 'topsecret'`, "SELECT ?"},
		{"literal ends in two backslashes", my, `SELECT 'C:\\', 'topsecret'`, "SELECT '?', '?'"},
		{"e string", pg, `SELECT E'a\'b', e'topsecret\\', c`, "SELECT E'?', e'?', c"},
		{"word ending in e", pg, `SELECT date'2026-01-01', 'topsecret'`, "SELECT date'?', '?'"},
		{"unicode string", pg, `SELECT U&'topsecret'`, "SELECT U&'?'"},
		{"hex number", my, "SELECT * FROM t WHERE k = 0xDEADBEEF", "SELECT * FROM t WHERE k = ?"},
		{"hex and bit strings", pg, "SELECT x'1F', B'101'", "SELECT x'?', B'?'"},
		{"short number", pg, "SELECT * FROM t1 WHERE pin = 42", "SELECT * FROM t1 WHERE pin = ?"},
		{"decimals", pg, "SELECT 12.50, .5, -3, 1e-9, 1_000", "SELECT ?, ?, -?, ?, ?"},
		{"apostrophe in identifier", pg, `SELECT "it's" FROM t WHERE a = 'topsecret'`, `SELECT "it's" FROM t WHERE a = '?'`},
		{"backslash in identifier", pg, `SELECT "a\", 'topsecret'`, `SELECT "a\", '?'`},
		{"apostrophe in backticks", my, "SELECT `it's` FROM t WHERE a = 'topsecret'", "SELECT `it's` FROM t WHERE a = '?'"},
		{"mysql double quotes", my, `SELECT * FROM u WHERE p = "it's topsecret" AND q = 'a"b'`, "SELECT * FROM u WHERE p = '?' AND q = '?'"},
		{"ansi quotes unknown", my, `SELECT "a\" , 'topsecret'`, "SELECT ?"},
		{"dollar quotes", pg, "SELECT $a$ topsecret $$ ' $a$, $$topsecret$$", "SELECT $?$, $?$"},
		{"dollar in a name", pg, "SELECT a$b$ FROM t WHERE c = 'topsecret'", "SELECT a$b$ FROM t WHERE c = '?'"},
		{"dollar in mysql", my, "SELECT $a$, 'b $a$ topsecret'", "SELECT ?"},
		{"parameters", pg, "SELECT $1, $22", "SELECT $1, $22"},
		{"create user", my, "CREATE USER 'app'@'%' IDENTIFIED BY 'topsecret'", "CREATE USER '?'@'?' IDENTIFIED ?"},
		{"alter user", my, "ALTER USER app IDENTIFIED BY PASSWORD topsecret", "ALTER USER app IDENTIFIED ?"},
		{"create user postgres", pg, "CREATE USER app PASSWORD 'topsecret'", "CREATE USER app PASSWORD ?"},
		{"alter user postgres", pg, "ALTER USER app WITH password topsecret", "ALTER USER app WITH password ?"},
		{"stray backslash", pg, `\topsecret`, "?"},
	}
	for _, tc := range cases {
		if got := CleanSQL(tc.in, tc.dialect); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Replacing a registered secret that holds a quote must not shift where the next literal starts.
func TestCleanSQLKeepsQuotesAroundKnownSecrets(t *testing.T) {
	secretmask.Add("known-value' , x")
	got := CleanSQL("SELECT 'known-value' , x, 'topsecret'", dbviewer.DialectPostgres)
	if strings.Contains(got, "topsecret") {
		t.Fatalf("leaked: %q", got)
	}
}
