package migrationlint

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func kinds(fs []Finding) string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return strings.Join(out, ",")
}

func TestLint(t *testing.T) {
	tests := []struct {
		name, dialect, sql, want string
	}{
		{"drop table", "", "DROP TABLE users;", KindDropTable},
		{"drop two tables", "", "drop table if exists a, public.b cascade", KindDropTable + "," + KindDropTable},
		{"drop schema", "", "DROP SCHEMA reporting CASCADE;", KindDropDatabase},
		{"drop column", "", "ALTER TABLE users DROP COLUMN email;", KindDropColumn},
		{"drop column bare", "", "alter table users drop email", KindDropColumn},
		{"drop constraint ok", "", "ALTER TABLE users DROP CONSTRAINT users_pkey, ALTER COLUMN a DROP DEFAULT, ALTER b DROP NOT NULL;", ""},
		{"drop partition", "mysql", "ALTER TABLE logs DROP PARTITION p0", KindDropPartition},
		{"truncate", "", "TRUNCATE TABLE ONLY events RESTART IDENTITY;", KindTruncate},
		{"index", "", "CREATE UNIQUE INDEX i ON users (email);", KindIndexBlocking},
		{"index concurrent", "", "CREATE INDEX CONCURRENTLY IF NOT EXISTS i ON users (email);", ""},
		{"index concurrent in tx", "", "BEGIN; CREATE INDEX CONCURRENTLY i ON users (email); COMMIT;", KindConcurrentInTx},
		{"index mysql", "mysql", "CREATE INDEX i ON users (email);", ""},
		{"drop index", "", "DROP INDEX i;", KindIndexBlocking},
		{"new table exempt", "", "CREATE TABLE t (id int); CREATE INDEX i ON t (id); ALTER TABLE t ADD COLUMN x int NOT NULL; UPDATE t SET x = 1; DROP TABLE t;", ""},
		{"if not exists not exempt", "", "CREATE TABLE IF NOT EXISTS t (id int); CREATE INDEX i ON t (id);", KindIndexBlocking},
		{"not null", "", "ALTER TABLE users ADD COLUMN age int NOT NULL;", KindNotNullNoDefault},
		{"not null default", "", "ALTER TABLE users ADD age int NOT NULL DEFAULT 0;", ""},
		{"nullable with check", "", "ALTER TABLE users ADD COLUMN age int CHECK (age IS NOT NULL);", ""},
		{"volatile default", "", "ALTER TABLE users ADD COLUMN k uuid NOT NULL DEFAULT gen_random_uuid();", KindTableRewrite},
		{"serial", "", "ALTER TABLE users ADD COLUMN n bigserial;", KindTableRewrite},
		{"set not null", "", "ALTER TABLE users ALTER COLUMN age SET NOT NULL;", KindSetNotNull},
		{"type", "", "ALTER TABLE users ALTER COLUMN id TYPE bigint;", KindTypeChange},
		{"set data type", "", "ALTER TABLE users ALTER id SET DATA TYPE numeric(10,2) USING id::numeric;", KindTypeChange},
		{"mysql modify", "mysql", "ALTER TABLE `users` MODIFY COLUMN `age` bigint;", KindTypeChange},
		{"fk", "", "ALTER TABLE a ADD CONSTRAINT f FOREIGN KEY (b) REFERENCES b (id) ON DELETE CASCADE;", KindConstraintLock},
		{"fk not valid", "", "ALTER TABLE a ADD CONSTRAINT f FOREIGN KEY (b) REFERENCES b (id) NOT VALID;", ""},
		{"unique", "", "ALTER TABLE a ADD UNIQUE (b);", KindConstraintLock},
		{"unique using index", "", "ALTER TABLE a ADD CONSTRAINT u UNIQUE USING INDEX i;", ""},
		{"delete", "", "DELETE FROM users;", KindDeleteNoWhere},
		{"delete where", "", "DELETE FROM users WHERE id = 1;", ""},
		{"where only in subquery", "", "UPDATE users SET a = (SELECT b FROM c WHERE c.id = 1);", KindUpdateNoWhere},
		{"cte delete", "", "WITH gone AS (DELETE FROM users RETURNING *) SELECT * FROM gone WHERE 1=1;", KindDeleteNoWhere},
		{"cte main update", "", "WITH x AS (SELECT 1) UPDATE users SET a = 1;", KindUpdateNoWhere},
		{"upsert", "", "INSERT INTO a (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET id = 2;", ""},
		{"other update words", "", "SELECT * FROM a FOR UPDATE; GRANT DELETE, UPDATE, TRUNCATE ON a TO r;", ""},
		{"vacuum full", "", "VACUUM FULL users;", KindTableRewrite},
		{"line comment", "", "-- DROP TABLE users;\nSELECT 1;", ""},
		{"nested block comment", "", "/* a /* DROP TABLE x; */ TRUNCATE y; */ SELECT 1;", ""},
		{"string", "", "INSERT INTO a VALUES ('x; DROP TABLE users; --', 'it''s');", ""},
		{"escape string", "", `INSERT INTO a VALUES (E'\'; DROP TABLE users; ');`, ""},
		{"mysql escape and hash", "mysql", "INSERT INTO a VALUES ('\\'; DROP TABLE u;'); # TRUNCATE u\n", ""},
		{"standard string backslash", "", `SELECT 'c:\'; DROP TABLE users;`, KindDropTable},
		{"dollar quoted", "", "CREATE FUNCTION f() RETURNS void AS $fn$ BEGIN DELETE FROM users; $$ x $$; END $fn$ LANGUAGE plpgsql;", ""},
		{"positional param", "", "SELECT $1, $2; TRUNCATE a;", KindTruncate},
		{"quoted identifier", "", `SELECT "drop table; x" FROM a; DELETE FROM "where";`, KindDeleteNoWhere},
		{"quoted where is not where", "", `UPDATE a SET "where" = 1;`, KindUpdateNoWhere},
		{"copy data", "", "COPY a (b) FROM stdin;\nDROP TABLE x;\n\\.\nSELECT 1;", ""},
		{"copy without terminator", "", "copy a from stdin; drop table b", KindDropTable + "," + KindUnparsed},
		{"copy same line before terminator", "", "copy a from stdin; drop table b;\n\\.\n", KindDropTable + "," + KindUnparsed},
		{"mysql executable comment", "mysql", "/*!40000 DROP TABLE a */; /*M!100100 TRUNCATE b */;", KindDropTable + "," + KindTruncate},
		{"mysql executable comment open", "mysql", "/*! select 1", KindUnparsed},
		{"postgres bang comment", "", "/*! DROP TABLE a */ select 1", ""},
		{"psql meta", "", "\\set x 1\nDROP TABLE a;", KindDropTable},
		{"unterminated", "", "SELECT 'abc; DROP TABLE a;", KindUnparsed},
		{"empty", "", " ;;; ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Lint(tt.sql, tt.dialect, 0)
			got := res.Findings
			if err != nil {
				t.Fatal(err)
			}
			if kinds(got) != tt.want {
				t.Fatalf("kinds = %q, want %q (%+v)", kinds(got), tt.want, got)
			}
			for _, f := range got {
				if f.Safer == "" || f.Line < 1 {
					t.Fatalf("incomplete finding %+v", f)
				}
			}
		})
	}
}

func TestLintLineAndRedaction(t *testing.T) {
	res, err := Lint("/*\n\n*/\nUPDATE users SET password = 'hunter2';", "", 0)
	got := res.Findings
	if err != nil || len(got) != 1 || got[0].Line != 4 {
		t.Fatalf("got %+v %v", got, err)
	}
	if strings.Contains(got[0].Statement, "hunter2") {
		t.Fatalf("literal leaked: %s", got[0].Statement)
	}
	if _, err := Lint("x", "oracle", 0); !errors.Is(err, ErrUnknownDialect) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckCommand(t *testing.T) {
	tests := []struct {
		name, command, want string
	}{
		{"psql c", `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -c "DROP TABLE users"`, KindDropTable},
		{"psql combined flag", `cd /app && psql -Atc 'truncate a'`, KindTruncate},
		{"psql long", `/usr/bin/psql --command='delete from a'`, KindDeleteNoWhere},
		{"mysql", `mysql -h db -e "DELETE FROM a"; echo done`, KindDeleteNoWhere},
		{"file is not visible", `psql -f migrations/001.sql`, ""},
		{"tool", `bin/rails db:migrate`, ""},
		{"not psql", `echo -c "DROP TABLE users"`, ""},
		{"ansi c", `psql -c $'DROP TABLE users'`, KindDropTable},
		{"ansi c escapes", `psql -c $'\x44ROP\tTABLE \165sers\n'`, KindDropTable},
		{"localised", `psql -c $"truncate a"`, KindTruncate},
		{"variable", `psql -c "$SQL"`, KindUnparsed},
		{"substitution", `psql -c "$(cat x.sql)"`, KindUnparsed},
		{"su", `su - postgres -c "psql -c 'drop table a'"`, KindDropTable},
		{"su long", `su postgres --command="psql -c 'truncate a'"`, KindTruncate},
		{"eval", `eval "psql -c 'delete from a'"`, KindDeleteNoWhere},
		{"eval words", `eval psql -c '"truncate a"'`, KindTruncate},
		{"parenthesised query", `psql -c "(select 1) union (select 2)"`, ""},
		{"nested shell", `sh -c 'psql -c "drop table a"'`, KindDropTable},
		{"nested twice", `/bin/bash -euc "sh -c 'mysql -e \"truncate a\"'"`, KindTruncate},
		{"argv", JoinArgv([]string{"/bin/sh", "-c", `psql -c "delete from a"`}), KindDeleteNoWhere},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := kinds(LintCommand(tt.command, 0).Findings); got != tt.want {
				t.Fatalf("kinds = %q, want %q", got, tt.want)
			}
		})
	}
	cmd := `psql -c "drop table a"`
	if n, err := CheckCommand(ModeWarn, cmd, 5); err != nil || !strings.Contains(n, KindDropTable) {
		t.Fatalf("warn: %q %v", n, err)
	}
	if _, err := CheckCommand(ModeBlock, cmd, 5); !errors.Is(err, ErrBlocked) {
		t.Fatalf("block: %v", err)
	}
	if n, err := CheckCommand(ModeOff, cmd, 5); n != "" || err != nil {
		t.Fatalf("off: %q %v", n, err)
	}
}

func TestLintIsBounded(t *testing.T) {
	tests := []struct{ name, sql string }{
		{"one huge drop", "drop table " + strings.Repeat("a,", 1<<19)},
		{"many statements", strings.Repeat("drop table a;", 1<<15)},
		{"long names", strings.Repeat("alter table "+strings.Repeat("t", 4096)+" drop c;", 100)},
		{"copy without terminator", strings.Repeat("copy a from stdin;\n", 1<<15)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			res, err := Lint(tt.sql, "", 10)
			runtime.ReadMemStats(&after)
			if err != nil || len(res.Findings) == 0 || len(res.Findings) > 10 {
				t.Fatalf("findings %d err %v", len(res.Findings), err)
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 64<<20 {
				t.Fatalf("allocated %d MiB", used>>20)
			}
		})
	}
	if res := LintCommand(strings.Repeat(`psql -c "drop table a";`, 50), 3); len(res.Findings) != 3 || !res.Truncated {
		t.Fatalf("command cap: %d %v", len(res.Findings), res.Truncated)
	}
}
