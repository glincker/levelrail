package backup

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// A real backup is taken, half the rows are deleted, and the table comes back beside the untouched original.
func TestRunTableRestore_Live(t *testing.T) {
	rt := liveRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	const src, dbName = "levelrail-test-table-restore", "tabledb"
	r := &DrillRunner{Runtime: rt, DBRestorer: &ContainerRestorer{Runtime: rt}, ImageFor: func(string, string) string { return "postgres:16-alpine" },
		DBInfo: func(context.Context, string) (string, string, error) { return store.EnginePostgres, "16-alpine", nil }}
	id, err := rt.Create(ctx, r.scratchSpec(src, store.EnginePostgres, "16-alpine", dbName))
	if err != nil {
		t.Skipf("cannot create postgres: %v", err)
	}
	t.Cleanup(func() { _ = removeScratch(context.Background(), rt, id) })
	if err := rt.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := (&ContainerRestorer{Runtime: rt}).waitEngineReady(ctx, store.EnginePostgres, src); err != nil {
		t.Fatal(err)
	}
	sql := func(q string) string {
		out, err := pgRead(ctx, rt, src, pgScript(q))
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return out
	}
	sql(`CREATE TYPE public.mood AS ENUM ('ok', 'sad'); CREATE TABLE public.users (id serial PRIMARY KEY);
		INSERT INTO public.users SELECT FROM generate_series(1, 5);
		CREATE TABLE public.orders (id serial PRIMARY KEY, user_id int REFERENCES public.users, note text, tags text[], m public.mood, twice int GENERATED ALWAYS AS (user_id * 2) STORED);
		INSERT INTO public.orders (user_id, note, tags, m) SELECT 1 + g % 5, CASE WHEN g % 3 = 0 THEN NULL ELSE E'tab\t\\. line\n' || g END, ARRAY['a,b', NULL], 'sad' FROM generate_series(1, 1000) g`)

	objects, hist := newMemObjects(), newMemHistory()
	hist.target = store.BackupTarget{ID: "bkt_test", Provider: store.BackupProviderCustom, Endpoint: "https://s3.invalid", Region: "r", Bucket: "b"}
	r.Store, r.Secrets, r.Downloader = hist, newTestSecrets(), objects
	backups := &Runner{Store: hist, Secrets: newTestSecrets(), Dumper: &ContainerDumper{Runtime: rt}, Uploader: objects}
	if err := backups.RunBackup(ctx, "bkh_t", dbName, store.EnginePostgres, src, "bkt_test"); err != nil {
		t.Fatal(err)
	}
	const digest = `SELECT md5(string_agg(t::text, '|' ORDER BY id)) FROM public.`
	whole := sql(digest + `orders t`)
	sql(`DELETE FROM public.orders WHERE id % 2 = 0`)
	half := sql(digest + `orders t`)

	spec := TableRestoreSpec{BackupID: "bkh_t", Schema: "public", Table: "orders", NewTable: "orders_restored"}
	live := TableRestoreLive{Runtime: rt, Container: src}
	rows, err := r.RunTableRestore(ctx, "tbr_live", hist.rows["bkh_t"], spec, live)
	if err != nil || rows != 1000 {
		t.Fatalf("rows = %d, err = %v", rows, err)
	}
	if got := sql(digest + `orders_restored t`); got != whole {
		t.Error("the restored rows differ from the backed up rows")
	}
	if got := sql(digest + `orders t`); got != half {
		t.Error("the original table changed")
	}
	if _, err := r.RunTableRestore(ctx, "tbr_again", hist.rows["bkh_t"], spec, live); err == nil {
		t.Error("an existing table was accepted as the new table")
	}

	// Domains are refused at any depth, whatever the scratch server says about them.
	sql(`CREATE DOMAIN public.pos AS int CHECK (VALUE > 0); CREATE TYPE public.pair AS (a int, b public.pos); CREATE TYPE public.span AS RANGE (subtype = public.pos)`)
	for typ, ok := range map[string]bool{
		"integer": true, "public.mood[]": true, "int4range": true, "public.pos": false, "public.pos[]": false, "public.pair": false,
		"public.pair[]": false, "public.span": false, "public.nope": false, "integer) ; DROP TABLE public.orders; --": false, "x'y": false,
	} {
		if _, err := liveTypes(ctx, live, scratchTable{Columns: []pgColumn{{Name: "c", Type: typ, Mod: -1}}}); (err == nil) != ok {
			t.Errorf("type %q: err = %v, want accepted %v", typ, err, ok)
		}
	}
	if got, err := liveTypes(ctx, live, scratchTable{Columns: []pgColumn{{Name: "c", Type: "numeric", Mod: 655366}}}); err != nil || got[0].Name != "numeric(10,2)" {
		t.Errorf("numeric(10,2) = %v, %v", got, err)
	}
	for typ, want := range map[string]liveType{
		"character": {"character(1900)", 7600, false}, "character[]": {"character(1900)[]", 7600, true}, "name[]": {"name[]", 64, true}, "text": {"text", 8, false},
	} {
		mod := int32(-1)
		if strings.HasPrefix(typ, "character") {
			mod = 1904
		}
		if got, err := liveTypes(ctx, live, scratchTable{Columns: []pgColumn{{Name: "c", Type: typ, Mod: mod}}}); err != nil || got[0] != want {
			t.Errorf("%s = %+v, %v, want %+v", typ, got, err, want)
		}
	}
	if err := tableOutcome(ctx, live, "tbr_live", spec); err != nil {
		t.Errorf("the finished table was not recognized: %v", err)
	}
	if err := tableOutcome(ctx, live, "tbr_other", spec); err == nil {
		t.Error("another run's table was taken for this run's")
	}
	if left, err := rt.ListByPrefix(ctx, "drill-tbr_"); err != nil || len(left) != 0 {
		t.Errorf("scratch containers left behind: %v %v", left, err)
	}
}
