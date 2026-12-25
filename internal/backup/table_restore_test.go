package backup

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// tableRuntime answers the few statements a table restore sends to one server.
type tableRuntime struct {
	docker.Runtime
	freeKB   string
	columns  string
	types    string
	writeErr error
	// hang cuts the write off at the run's deadline. outcome is then the answer about the new table.
	hang    bool
	outcome string
	rows    string

	created, removed []string
	script, stdin    string
	typeQuery        string
}

func (f *tableRuntime) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	f.created = append(f.created, s.Name)
	return "scratch-1", nil
}
func (f *tableRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return nil, nil
}
func (f *tableRuntime) Start(context.Context, string) error { return nil }
func (f *tableRuntime) Remove(_ context.Context, id string, _ bool) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *tableRuntime) Exec(ctx context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	all, out := strings.Join(cmd, "\n"), "2"
	switch {
	case strings.Contains(all, "pg_stat_activity"):
		out = "0"
	case strings.Contains(all, "obj_description"):
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out = f.outcome
	case strings.Contains(all, "to_regtype"):
		f.typeQuery, out = all, f.types
	case strings.Contains(all, "df -Pk"):
		out = f.freeKB
	case strings.Contains(all, "new_table_exists"):
		out = `{"schema_exists":true,"table_exists":true,"estimated_rows":1,"table_bytes":8192,"database_bytes":8192}`
	case strings.Contains(all, "format_type"):
		out = `{"bytes":8192,"family":[["public","orders"]],"columns":` + f.columns + `}`
	case strings.Contains(all, "TO STDOUT"):
		out = f.rows
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (f *tableRuntime) ExecWithInput(ctx context.Context, _ string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	b, err := io.ReadAll(in)
	f.script, f.stdin = strings.Join(cmd, "\n"), string(b)
	if f.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.writeErr != nil {
		return nil, f.writeErr
	}
	return io.NopCloser(bytes.NewReader(nil)), err
}

func TestRunTableRestore(t *testing.T) {
	const (
		dump  = "create table orders ();\n-- PostgreSQL database dump complete\n"
		cols  = `[{"name":"id","type":"integer","mod":-1,"not_null":true},{"name":"we\"ird","type":"character varying","mod":24,"not_null":false}]`
		types = `[{"type":"integer","walk":{"refused":false,"width":8}},{"type":"character varying(20)","walk":{"refused":false,"width":8}}]`
		data  = "1\tada\n2\tbob\n"
		plent = "99999999"
	)
	spec := TableRestoreSpec{BackupID: "bkh_1", Schema: "public", Table: "orders", NewTable: "orders_restored_20261224"}
	refused := func(stderr string) error { return &docker.ExecExitError{ExitCode: 3, Stderr: stderr} }
	for _, tc := range []struct {
		name                  string
		cols, scratchFree     string
		liveFree, dump        string
		writeErr, recheck     error
		wantErr, wantNotInErr string
		types, data, outcome  string
	}{
		{name: "copies", cols: cols, scratchFree: plent, liveFree: plent, dump: dump},
		{name: "scratch disk too small", cols: cols, scratchFree: "10", liveFree: plent, dump: dump, wantErr: ErrTableRestoreSpace.Error()},
		{name: "live disk too small", cols: cols, scratchFree: plent, liveFree: "10", dump: dump, wantErr: ErrTableRestoreSpace.Error()},
		{name: "table not in backup", cols: "[]", scratchFree: plent, liveFree: plent, dump: dump, wantErr: "the backup has no table public.orders"},
		{name: "cut off backup", cols: cols, scratchFree: plent, liveFree: plent, dump: "create table", wantErr: "truncated"},
		{name: "database changed", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, recheck: errors.New("the database changed"), wantErr: "the database changed"},
		{name: "engine text never leaks a cell", cols: cols, scratchFree: plent, liveFree: plent, dump: dump,
			writeErr: refused(`ERROR: invalid input value for enum mood: "cell-private"`), wantErr: "enum value", wantNotInErr: "cell-private"},
		{name: "missing rows", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, writeErr: refused("ERROR: division by zero"), wantErr: "incomplete"},
		{name: "type with a backslash", cols: `[{"name":"id","type":"integer\\","mod":-1}]`, scratchFree: plent, liveFree: plent, dump: dump, wantErr: "backslash or control character"},
		{name: "type with a line break", cols: `[{"name":"id","type":"integer\n","mod":-1}]`, scratchFree: plent, liveFree: plent, dump: dump, wantErr: "backslash or control character"},
		{name: "column name with a backslash", cols: `[{"name":"i\\d","type":"integer","mod":-1}]`, scratchFree: plent, liveFree: plent, dump: dump, wantErr: "backslash or control character"},
		{name: "type unknown to the database", cols: cols, scratchFree: plent, liveFree: plent, dump: dump,
			types: `[{"type":"integer","walk":{"refused":false,"width":8}},{"type":null,"walk":{"refused":false,"width":8}}]`, wantErr: "a type the database does not have"},
		{name: "domain", cols: cols, scratchFree: plent, liveFree: plent, dump: dump,
			types: `[{"type":"integer","walk":{"refused":false,"width":8}},{"type":"public.d[]","walk":{"refused":true,"width":8}}]`, wantErr: "uses a domain"},
		{name: "more rows than reported", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, data: data + "3\teve\n",
			writeErr: refused("ERROR: division by zero"), wantErr: "more rows or data"},
		{name: "cut off, table is there", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, outcome: "yes"},
		{name: "cut off, no table", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, outcome: "no", wantErr: "public.orders_restored_20261224 was not created"},
		{name: "cut off, no answer", cols: cols, scratchFree: plent, liveFree: plent, dump: dump, outcome: "?", wantErr: "not known whether"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_DATA_DIR", "")
			objs, hist := newMemObjects(), newMemHistory()
			hist.target = store.BackupTarget{ID: "bkt_test", Provider: store.BackupProviderCustom, Endpoint: "https://s3.invalid", Region: "r", Bucket: "b"}
			objs.objects["db/main.sql"] = []byte(tc.dump)
			bh := store.BackupHistory{ID: "bkh_1", DatabaseName: "main", TargetID: "bkt_test", ObjectKey: "db/main.sql", Status: store.BackupStatusSucceeded, SizeBytes: int64(len(tc.dump))}
			scratch := &tableRuntime{freeKB: tc.scratchFree, columns: tc.cols, rows: cmp.Or(tc.data, data)}
			live := &tableRuntime{freeKB: tc.liveFree, writeErr: tc.writeErr, types: cmp.Or(tc.types, types), hang: tc.outcome != "", outcome: tc.outcome}
			r := &DrillRunner{
				Store: hist, Secrets: newTestSecrets(), Downloader: objs, Prober: objs, Runtime: scratch, DBRestorer: noopDBRestorer{},
				DBInfo:   func(context.Context, string) (string, string, error) { return store.EnginePostgres, "16", nil },
				ImageFor: func(string, string) string { return "postgres:16" },
			}
			if live.hang {
				r.TimeoutFn = func() time.Duration { return 200 * time.Millisecond }
			}
			rows, err := r.RunTableRestore(context.Background(), "tbr_1", bh, spec,
				TableRestoreLive{Runtime: live, Container: "db-main", Recheck: func(context.Context, []TableName) error { return tc.recheck }})
			if len(scratch.created) != 1 || scratch.created[0] != "drill-tbr_1" || len(scratch.removed) != 1 {
				t.Fatalf("scratch created %v removed %v", scratch.created, scratch.removed)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || (tc.wantNotInErr != "" && strings.Contains(err.Error(), tc.wantNotInErr)) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if tc.writeErr == nil && !live.hang && live.script != "" {
					t.Fatalf("a refused run wrote to the live database: %s", live.script)
				}
				return
			}
			if err != nil || rows != 2 || live.stdin != "1\tada\n2\tbob\n" {
				t.Fatalf("rows = %d, stdin = %q, err = %v", rows, live.stdin, err)
			}
			for _, want := range []string{
				"SET standard_conforming_strings = on;", "from backup bkh_1, restore tbr_1'", "--single-transaction", "ON_ERROR_STOP=1",
				`CREATE TABLE "public"."orders_restored_20261224" ("id" integer NOT NULL, "we""ird" character varying(20))`,
				"ENABLE ROW LEVEL SECURITY", ` = 2 THEN 1 ELSE 0 END`,
			} {
				if !strings.Contains(live.script, want) {
					t.Errorf("live script lacks %q:\n%s", want, live.script)
				}
			}
			if !strings.Contains(live.typeQuery, `(1, 'character varying', 24)`) {
				t.Errorf("types were not sent as quoted text:\n%s", live.typeQuery)
			}
			if strings.Contains(live.script, `"public"."orders"`) || strings.Contains(live.script, "DROP") {
				t.Errorf("live script names the original table:\n%s", live.script)
			}
		})
	}
}

func TestTableRestoreSpecValidate(t *testing.T) {
	long := strings.Repeat("a", 62) + "é"
	if got := RestoredTableName(long, "_restored_20261224"); len(got) > maxPGIdentifier || !strings.HasSuffix(got, "_restored_20261224") {
		t.Errorf("RestoredTableName = %q", got)
	}
	for _, s := range []TableRestoreSpec{
		{Schema: "public", Table: "a", NewTable: "a"},
		{Schema: "pg_catalog", Table: "a", NewTable: "b"},
		{Schema: "public", Table: "a", NewTable: long},
		{Schema: "public", Table: "a\\", NewTable: "b"},
		{Schema: "public", Table: "", NewTable: "b"},
	} {
		if err := s.Validate(); !errors.Is(err, ErrTableRestoreName) {
			t.Errorf("Validate(%+v) = %v", s, err)
		}
	}
}

func TestRowMeterChargesStoredWidth(t *testing.T) {
	short := strings.Repeat("x\n", 100)
	array := "{" + strings.Repeat("x,", 99) + "x}\n"
	for _, tc := range []struct {
		name, data   string
		typ          liveType
		rows, budget int64
		trips        bool
	}{
		{"padded character(1900)", short, liveType{Width: 1900 * 4}, 100, 100 * 1900 * 4, true},
		{"padded character(1900) that fits", short, liveType{Width: 1900 * 4}, 100, 100 * 1900 * 5, false},
		{"same rows as text", short, liveType{Width: 8}, 100, 100 * 100, false},
		{"array of wide elements", array, liveType{Width: 64, Nested: true}, 1, 100 * 64, true},
		{"array that fits", array, liveType{Width: 64, Nested: true}, 1, 100 * 70, false},
		{"commas in plain text", array, liveType{Width: 64}, 1, 1000, false},
	} {
		m := newRowMeter(strings.NewReader(tc.data), tc.rows, tc.budget, []liveType{tc.typ})
		if _, err := io.ReadAll(m); (err != nil) != tc.trips || m.tripped.Load() != tc.trips {
			t.Errorf("%s: err = %v, want trip %v", tc.name, err, tc.trips)
		}
	}
}
