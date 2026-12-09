package dbviewer

import "testing"

func TestClickHouseGuard(t *testing.T) {
	cases := []struct {
		sql string
		ok  bool
	}{
		{"SELECT 1", true},
		{"select toString(id), count() from db.events where id in (1, 2) group by id order by 1 limit 10;", true},
		{"WITH x AS (SELECT sumIf(v, v > 0) AS s FROM t) SELECT quantile(0.9)(s) FROM x", true},
		{"SHOW TABLES FROM analytics", true},
		{"SHOW CREATE TABLE a.b", true},
		{"DESCRIBE TABLE `odd name`", true},
		{"EXPLAIN SELECT * FROM t", true},
		{"SELECT 'url(x) -- settings' AS note", true},
		{"SELECT * FROM url('http://x/y', CSV)", false},
		{"SELECT * FROM file('/etc/passwd', LineAsString)", false},
		{"SELECT file('a')", false},
		{"SELECT * FROM remote('h', db.t)", false},
		{"SELECT * FROM remoteSecure('h', db.t)", false},
		{"SELECT * FROM s3('https://b/k')", false},
		{"SELECT * FROM mysql('h:3306', 'd', 't', 'u', 'p')", false},
		{"SELECT * FROM postgresql('h:5432', 'd', 't', 'u', 'p')", false},
		{"SELECT * FROM executable('a.sh', TSV, 'x String')", false},
		{"SELECT * FROM merge('db', '.*')", false},
		{"SELECT * FROM `url`('http://x', CSV)", false},
		{"SELECT * FROM url /* c */ ('http://x', CSV)", false},
		{"SELECT 1 WHERE 1 IN url('http://x', CSV)", false},
		{"DESCRIBE TABLE url('http://x', CSV)", false},
		{"SELECT dictGet('d', 'a', 1)", false},
		{"SELECT 1 SETTINGS max_memory_usage = 0", false},
		{"SELECT 1; DROP TABLE t", false},
		{"SELECT 1 INTO OUTFILE '/tmp/x'", false},
		{"SELECT 1 FORMAT Native", false},
		{"INSERT INTO t VALUES (1)", false},
		{"SET readonly = 0", false},
		{"SELECT 1 SETTINGS readonly = DEFAULT", false},
		{"SELECT 1 SETTINGS max_memory_usage = DEFAULT", false},
		{"SET max_execution_time = DEFAULT", false},
		{"SYSTEM SHUTDOWN", false},
		{"SHOW CREATE USER default", false},
		{"SELECT $$ x $$", false},
		{"SELECT 1 # c", false},
		{"SELECT 'a\\' , file('x')", false},
		{"SELECT query FROM system.query_log", false},
		{"SELECT query FROM `system`.query_log", false},
		{`SELECT query FROM "System"."processes"`, false},
		{"SHOW TABLES FROM `system`", false},
		{"SHOW TABLES FROM 'system'", false},
		{"SHOW CREATE TABLE `system`.query_log", false},
		{"SELECT 'system' AS note", true},
		{"SELECT ‘a’", false},
		{"", false},
	}
	for _, c := range cases {
		if _, err := Check(DialectClickHouse, c.sql, false); (err == nil) != c.ok {
			t.Errorf("%q: allowed=%v want %v (err %v)", c.sql, err == nil, c.ok, err)
		}
	}
	if _, err := Check(DialectClickHouse, "SELECT 1", true); err == nil {
		t.Error("write mode must be refused")
	}
}
