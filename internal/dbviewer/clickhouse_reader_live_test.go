package dbviewer

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Needs APP_LIVE_CH_CONTAINER: a throwaway managed-style ClickHouse container
// with CLICKHOUSE_USER/PASSWORD and access management enabled.
func TestLiveClickHouseReader(t *testing.T) {
	tg := liveTarget(t, "APP_LIVE_CH_CONTAINER", DialectClickHouse)
	tg.Limits.MaxMemoryBytes = 256 << 20
	tg.ReaderPassword = "live-reader-value-1"
	ctx := context.Background()

	admin := func(sql string) {
		t.Helper()
		if _, err := execText(ctx, tg.Exec, tg.ContainerID, clickhouseReaderApply, sql); err != nil {
			t.Fatalf("admin %q: %v", sql, wrapExecError(ctx, err))
		}
	}
	admin("DROP USER IF EXISTS " + ExplorerRole + "; DROP DATABASE IF EXISTS lr_live; CREATE DATABASE lr_live; " +
		"CREATE TABLE lr_live.items (id UInt32, name String) ENGINE = MergeTree ORDER BY id; INSERT INTO lr_live.items VALUES (1, 'a'), (2, 'b')")

	if _, err := tg.RunTrusted(ctx, "select 1"); !errors.Is(err, errClickHouseReader) {
		t.Fatalf("before the user exists: err = %v", err)
	}

	ensure := func(want bool, why string) {
		t.Helper()
		changed, err := EnsureClickHouseReader(ctx, tg.Exec, tg.ContainerID, tg.ReaderPassword, tg.Limits)
		if err != nil || changed != want {
			t.Fatalf("%s: changed = %v err = %v, want %v", why, changed, err, want)
		}
	}
	ensure(true, "first create")
	ensure(false, "second pass")
	for _, drift := range []string{
		"DROP USER " + ExplorerRole,
		"GRANT CREATE TEMPORARY TABLE, URL ON *.* TO " + ExplorerRole,
		"ALTER USER " + ExplorerRole + " HOST ANY",
		"ALTER USER " + ExplorerRole + " SETTINGS NONE",
		"CREATE ROLE IF NOT EXISTS lr_role; GRANT INSERT ON lr_live.* TO lr_role; GRANT lr_role TO " + ExplorerRole,
	} {
		admin(drift)
		ensure(true, drift)
		ensure(false, "after "+drift)
	}
	// A user of the same name that Levelrail did not create is left alone.
	for _, theirs := range []string{
		"IDENTIFIED WITH plaintext_password BY 'owner-value'",
		"NOT IDENTIFIED",
	} {
		admin("DROP USER " + ExplorerRole + "; CREATE USER " + ExplorerRole + " " + theirs + "; GRANT SELECT ON *.* TO " + ExplorerRole)
		if _, err := EnsureClickHouseReader(ctx, tg.Exec, tg.ContainerID, tg.ReaderPassword, tg.Limits); !errors.Is(err, ErrClickHouseForeignUser) {
			t.Fatalf("%s: ensure err = %v", theirs, err)
		}
		if _, err := tg.RunTrusted(ctx, "select 1"); !errors.Is(err, ErrClickHouseForeignUser) {
			t.Fatalf("%s: explorer err = %v", theirs, err)
		}
	}
	admin("DROP USER " + ExplorerRole)
	ensure(true, "after the owner dropped theirs")
	tg.Limits.MaxRows = 40
	ensure(true, "console limit change")
	ensure(false, "after console limit change")

	old := tg.ReaderPassword
	tg.ReaderPassword = "live-reader-value-2"
	ensure(true, "password drift")
	stale := tg
	stale.ReaderPassword = old
	if _, err := stale.RunTrusted(ctx, "select 1"); !errors.Is(err, errClickHouseReader) {
		t.Fatalf("old password: err = %v", err)
	}

	res, err := tg.RunTrusted(ctx, "select currentUser(), count() from lr_live.items")
	if err != nil || len(res.Rows) != 1 || cell(res.Rows[0], 0) != ExplorerRole || cell(res.Rows[0], 1) != "2" {
		t.Fatalf("read: %+v %v", res, err)
	}
	if _, err := tg.Schema(ctx); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := tg.TableStructure(ctx, "lr_live", "items"); err != nil {
		t.Fatalf("structure: %v", err)
	}
	if _, err := tg.TablePage(ctx, PageQuery{Schema: "lr_live", Table: "items", Limit: 10}); err != nil {
		t.Fatalf("page: %v", err)
	}
	if _, err := tg.Evidence(ctx); err != nil {
		t.Fatalf("evidence: %v", err)
	}

	// RunTrusted skips the statement guard, so only the server refuses these.
	for _, sql := range []string{
		"select * from system.users",
		"select * from system.query_log",
		"show users",
		"show create user default",
		"select * from file('/etc/passwd', 'LineAsString')",
		"select file('/etc/passwd')",
		"select * from url('http://127.0.0.1:8123/ping', LineAsString)",
		"select * from s3('http://127.0.0.1:1/bucket/key', 'CSV', 'a String')",
		"select * from remote('127.0.0.1', system.one)",
		"select * from cluster('default', system.one)",
		"select * from executable('x.sh', 'CSV', 'a String')",
		"select * from mysql('127.0.0.1:1', 'd', 't', 'u', 'p')",
		"set readonly = 0",
		"select 1 settings max_execution_time = 6",
		"select 1 settings max_execution_time = 0",
		"set max_memory_usage = 0",
		"select 1 settings max_memory_usage = 1000000000000",
		"select 1 settings max_result_rows = 0",
		"set max_result_bytes = 999999999",
		"select 1 settings timeout_overflow_mode = 'break'",
		"set result_overflow_mode = 'throw'",
		"select 1 settings readonly = 0",
		"insert into lr_live.items values (3, 'c')",
		"create table lr_live.x (a UInt8) engine = Memory",
		"create temporary table x (a UInt8)",
		"drop table lr_live.items",
		"create user lr_other",
		"alter user " + ExplorerRole + " host any",
		"system flush logs",
	} {
		_, err := tg.RunTrusted(ctx, sql)
		var qe *QueryError
		if !errors.As(err, &qe) {
			t.Errorf("%q: err = %v, want a server refusal", sql, err)
			continue
		}
		code, _, _ := strings.Cut(qe.Message, "DB::Exception")
		t.Logf("%q refused: %s%.90s", sql, code, strings.TrimPrefix(qe.Message, code))
	}

	// Measured, not enforced: some versions accept "= DEFAULT", which only the guard refuses.
	for _, sql := range []string{
		"select getSetting('readonly') settings readonly = DEFAULT",
		"select getSetting('max_memory_usage') settings max_memory_usage = DEFAULT",
	} {
		res, err := tg.RunTrusted(ctx, sql)
		if err != nil {
			t.Logf("%q refused", sql)
			continue
		}
		t.Logf("%q ACCEPTED, value %s", sql, cell(res.Rows[0], 0))
	}
}
