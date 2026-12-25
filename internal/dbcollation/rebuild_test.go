package dbcollation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeIndex struct {
	Index
	usable bool
}

// fakePG answers the package's own statements for one database.
type fakePG struct {
	server  serverFacts
	facts   facts
	indexes []*fakeIndex
	freeKB  int64
	glibc   string
	// reindex holds the SQLSTATE a rebuild of an index ends with.
	reindex map[string]string
	order   []string
	alters  []string
	nextOID int64
	// scan and hang run while the partition scan or a rebuild is in work.
	scan, hang func(context.Context)
	// gone removes an index while it is rebuilt, dropCode refuses to drop a copy.
	gone, dropCode string
	canceled       bool
}

type failReader struct{ err error }

func (f failReader) Read([]byte) (int, error) { return 0, f.err }

func newFakePG(major int) *fakePG {
	f := &fakePG{freeKB: 1 << 30, reindex: map[string]string{}, nextOID: 100, server: serverFacts{Major: major},
		facts: facts{Recorded: "2.36", Actual: "2.41", Libc: "2.41", Sorted: true}}
	f.server.Databases = append(f.server.Databases, struct {
		Name    string `json:"name"`
		Connect bool   `json:"connect"`
	}{"main", true})
	for n, name := range []string{"users_email_key", "orders_note_idx"} {
		f.indexes = append(f.indexes, &fakeIndex{usable: true, Index: Index{OID: int64(n + 1), File: int64(n + 1), TableOID: int64(n + 50), Schema: "public",
			Table: strings.Split(name, "_")[0], Name: name, Columns: "email", Bytes: int64(1000 * (n + 1)), Unique: n == 0, Default: true, PlainColumns: []string{"email"}}})
	}
	return f
}

func (f *fakePG) ExecWithInput(ctx context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	in, _ := io.ReadAll(stdin)
	if f.hang != nil && strings.Contains(string(in), "REINDEX") {
		f.hang(ctx)
		return io.NopCloser(failReader{ctx.Err()}), nil
	}
	if f.scan != nil && strings.Contains(string(in), "pg_get_partition_constraintdef") {
		f.scan(ctx)
	}
	out, code := f.answer(cmd, string(in))
	if code != "" {
		return io.NopCloser(failReader{&docker.ExecExitError{ExitCode: 3, Stderr: "WARNING:  01000\npsql:<stdin>:3: ERROR:  " + code + "\n"}}), nil
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (f *fakePG) answer(cmd []string, script string) (out, code string) {
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	switch {
	case cmd[0] == "printenv":
		return "main\n", ""
	case cmd[0] == "getconf":
		return "glibc " + f.glibc + "\n", ""
	case cmd[0] == "sh":
		return fmt.Sprint(f.freeKB), ""
	case strings.Contains(script, "'databases', ("):
		return js(f.server), ""
	case strings.Contains(script, "'partitions', "):
		v := f.facts
		for _, i := range f.indexes {
			if i.usable {
				v.Indexes = append(v.Indexes, i.Index)
			} else {
				v.Invalid = append(v.Invalid, InvalidIndex{OID: i.OID, Schema: i.Schema, Table: i.Table, Name: i.Name, Leftover: true})
			}
		}
		return js(v), ""
	case strings.Contains(script, "WHERE i.indrelid = "):
		list := []tableIndex{}
		for _, i := range f.indexes {
			if strings.Contains(script, fmt.Sprintf("WHERE i.indrelid = %d;", i.TableOID)) {
				list = append(list, tableIndex{OID: i.OID, File: i.File, Name: i.Name, Usable: i.usable})
			}
		}
		return js(list), ""
	case strings.Contains(script, "REINDEX INDEX CONCURRENTLY"):
		for _, i := range f.indexes {
			if !strings.Contains(script, `"public"."`+i.Name+`"`) {
				continue
			}
			f.order = append(f.order, i.Name)
			f.nextOID++
			if f.gone == i.Name {
				f.indexes = slices.DeleteFunc(f.indexes, func(x *fakeIndex) bool { return x == i })
				return "", codeNoTable
			}
			if c := f.reindex[i.Name]; c != "" {
				left := *i
				left.OID, left.File, left.Name, left.usable = f.nextOID, f.nextOID, i.Name+"_ccnew", false
				f.indexes = append(f.indexes, &left)
				return "", c
			}
			i.OID, i.File = f.nextOID, f.nextOID
			return "", ""
		}
	case strings.Contains(script, "pg_get_partition_constraintdef"):
		if f.canceled {
			return "", codeCanceled
		}
		return "f", ""
	case strings.Contains(script, "DROP INDEX CONCURRENTLY"):
		if f.dropCode != "" {
			return "", f.dropCode
		}
		f.indexes = slices.DeleteFunc(f.indexes, func(i *fakeIndex) bool {
			return !i.usable && strings.Contains(script, fmt.Sprintf("i.indexrelid = %d ", i.OID))
		})
		return "", ""
	case strings.Contains(script, "HAVING count(*) > 1"):
		return "3", ""
	case strings.Contains(script, "ALTER DATABASE"):
		f.alters = append(f.alters, script)
		if strings.Contains(script, "REFRESH COLLATION VERSION") {
			f.facts.Recorded = f.facts.Actual
		}
		if _, v, ok := strings.Cut(script, markerSetting+" TO '"); ok {
			f.facts.Marker, _, _ = strings.Cut(v, "'")
		}
		return "", ""
	}
	return "", "42601"
}

func (f *fakePG) names() (out []string) {
	for _, i := range f.indexes {
		out = append(out, i.Name)
	}
	return out
}

func open(t *testing.T, f *fakePG) Server {
	t.Helper()
	s, err := Open(t.Context(), f, "c1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func options() Options {
	return Options{RunID: "r1", LockWait: time.Minute, IndexTimeout: time.Minute, CountTimeout: time.Minute, DiskPercent: 300}
}

func TestCheckBaseChange(t *testing.T) {
	for _, tc := range []struct {
		engine, from, to string
		refused          bool
	}{
		{store.EnginePostgres, "17", "17-alpine", true},
		{store.EnginePostgres, "17.2-alpine3.20", "17.2", true},
		{store.EnginePostgres, "17.2", "17.4", false},
		{store.EnginePostgres, "17-alpine", "17.4-alpine", false},
		{store.EngineRedis, "7", "7-alpine", false},
	} {
		if err := CheckBaseChange(tc.engine, tc.from, tc.to); (err != nil) != tc.refused {
			t.Errorf("%s %s to %s = %v", tc.engine, tc.from, tc.to, err)
		}
	}
}

func TestCheckVerdict(t *testing.T) {
	for name, tc := range map[string]struct {
		major  int
		change func(*fakePG)
		state  string
		reason string
		count  int
	}{
		"version differs":          {17, nil, StateChanged, ReasonVersionDiffers, 2},
		"same version":             {17, func(f *fakePG) { f.facts.Recorded = "2.41" }, StateOK, "", 0},
		"C collation":              {17, func(f *fakePG) { f.facts.Sorted = false; f.indexes = nil }, StateOK, "", 0},
		"built on glibc, now musl": {17, func(f *fakePG) { f.server.Musl = true; f.facts.Actual, f.facts.Libc = "", "" }, StateChanged, ReasonLibraryGone, 2},
		"musl reports nothing": {17, func(f *fakePG) {
			f.server.Musl = true
			f.facts.Recorded, f.facts.Actual, f.facts.Libc = "", "", ""
		}, StateUnknown, ReasonNoVersion, 2},
		"made on musl, now glibc": {17, func(f *fakePG) { f.facts.Recorded = "" }, StateChanged, ReasonLibraryGone, 2},
		"only a partition's collation": {17, func(f *fakePG) {
			f.facts.Recorded, f.facts.Partitions = "2.41", []Partition{{OID: 7, Stale: true}}
		}, StateChanged, ReasonNamedCollation, 0},
		"14 cannot tell":                {14, func(f *fakePG) { f.facts.Recorded = "2.41" }, StateUnknown, ReasonNoVersion, 2},
		"14 after a rebuild":            {14, func(f *fakePG) { f.facts.Recorded, f.facts.Marker = "2.41", "glibc 2.41" }, StateOK, "", 0},
		"other library after a rebuild": {14, func(f *fakePG) { f.facts.Recorded, f.facts.Marker = "2.41", "musl" }, StateChanged, ReasonLibraryGone, 2},
		"too old":                       {11, nil, StateUnreadable, ReasonTooOld, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakePG(tc.major)
			if tc.change != nil {
				tc.change(f)
			}
			rep, err := Check(t.Context(), open(t, f), nil)
			if err != nil {
				t.Fatal(err)
			}
			d := rep.Databases[0]
			if d.State != tc.state || d.Reason != tc.reason || len(d.Indexes) != tc.count {
				t.Fatalf("got %s %s with %d indexes", d.State, d.Reason, len(d.Indexes))
			}
		})
	}
}

func TestRebuildAcceptsOnlyAfterEveryIndex(t *testing.T) {
	f := newFakePG(17)
	f.reindex["users_email_key"] = codeUnique
	s := open(t, f)
	rebuilt := map[string]bool{}
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := options()
	o.Rebuilt = func(key string) { rebuilt[key] = true }
	p, err := Rebuild(t.Context(), s, rep, o)
	if err != nil {
		t.Fatal(err)
	}
	if p.Done != 1 || len(p.Problems) != 1 || len(p.Accepted) != 0 || len(f.alters) != 0 {
		t.Fatalf("duplicates: %+v, alters %v", p, f.alters)
	}
	got := p.Problems[0]
	if got.Kind != ProblemDuplicates || got.Code != codeUnique || got.Table != "users" || got.Groups == nil || *got.Groups != 3 || !strings.Contains(got.Message, "public.users") {
		t.Fatalf("problem = %+v", got)
	}
	if slices.Contains(f.names(), "users_email_key_ccnew") {
		t.Fatal("the unfinished copy was left behind")
	}

	// The person removed the duplicates: only the failed index is left to do.
	delete(f.reindex, "users_email_key")
	f.order = nil
	if rep, err = Check(t.Context(), s, rebuilt); err != nil {
		t.Fatal(err)
	}
	p, err = Rebuild(t.Context(), s, rep, o)
	if err != nil || !slices.Equal(f.order, []string{"users_email_key"}) || !slices.Equal(p.Accepted, []string{"main"}) {
		t.Fatalf("second run = %+v, %v, rebuilt %v", p, err, f.order)
	}
	if f.facts.Recorded != "2.41" {
		t.Fatalf("recorded = %s", f.facts.Recorded)
	}
}

func TestRebuildStopsAndRefusesWithoutSpace(t *testing.T) {
	f := newFakePG(14)
	s := open(t, f)
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	o := options()
	o.Stop = stop
	o.Rebuilt = func(string) { close(stop) }
	p, err := Rebuild(t.Context(), s, rep, o)
	if !errors.Is(err, ErrStopped) || p.Done != 1 || len(f.alters) != 0 {
		t.Fatalf("stopped run = %+v, %v", p, err)
	}

	o = options()
	denied := errors.New("no longer allowed")
	o.Recheck = func(context.Context) error { return denied }
	f.order = nil
	if _, err := Rebuild(t.Context(), s, rep, o); !errors.Is(err, denied) || len(f.order) != 0 {
		t.Fatalf("denied run = %v, rebuilt %v", err, f.order)
	}

	f = newFakePG(14)
	f.freeKB = 1
	s = open(t, f)
	if rep, err = Check(t.Context(), s, nil); err != nil {
		t.Fatal(err)
	}
	p, err = Rebuild(t.Context(), s, rep, options())
	if err != nil || len(f.order) != 0 || len(p.Problems) != 2 || p.Problems[0].Kind != ProblemDisk || len(p.Accepted) != 0 {
		t.Fatalf("full disk = %+v, %v, rebuilt %v", p, err, f.order)
	}
}

func TestConnectionValueIsQuoted(t *testing.T) {
	s := Server{user: `o'brien\`, readLimit: time.Second}
	cmd := s.psql("dbname=x host=evil", checkApp)
	if cmd[0] != "psql" || !strings.HasPrefix(cmd[len(cmd)-1], `dbname='dbname=x host=evil' user='o\'brien\\' `) || !strings.Contains(cmd[len(cmd)-1], " client_encoding=UTF8 ") {
		t.Fatalf("cmd = %q", cmd)
	}
}

func TestRebuildNamesWhatItCannotFind(t *testing.T) {
	f := newFakePG(16)
	f.reindex["orders_note_idx"], f.gone = codeNoTable, "users_email_key"
	s := open(t, f)
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Rebuild(t.Context(), s, rep, options())
	if err != nil || len(p.Problems) != 1 || len(p.Accepted) != 0 {
		t.Fatalf("run = %+v, %v", p, err)
	}
	if got := p.Problems[0]; got.Kind != ProblemSearchPath || !strings.Contains(got.Message, `REINDEX INDEX CONCURRENTLY "public"."orders_note_idx";`) {
		t.Fatalf("problem = %+v", got)
	}
}

func TestRebuildReportsRefusedLeftover(t *testing.T) {
	f := newFakePG(17)
	f.indexes = append(f.indexes, &fakeIndex{Index: Index{OID: 9, File: 9, TableOID: 50, Schema: "public", Table: "users", Name: "users_email_key_ccnew"}})
	f.dropCode = codeLock
	s := open(t, f)
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := options()
	o.RemoveLeftovers = true
	p, err := Rebuild(t.Context(), s, rep, o)
	if err != nil || len(p.Problems) != 1 || p.Problems[0].Kind != ProblemLeftover || p.Problems[0].Index != "users_email_key_ccnew" || len(p.Accepted) != 1 {
		t.Fatalf("run = %+v, %v", p, err)
	}
}

func TestStopReachesThePartitionScan(t *testing.T) {
	f := newFakePG(17)
	f.facts.Partitions = []Partition{{OID: 7, Schema: "public", Table: "p1", Plain: true}}
	s := open(t, f)
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop, o := make(chan struct{}), options()
	o.Stop = stop
	f.scan = func(context.Context) { close(stop); f.canceled = true }
	p, err := Rebuild(t.Context(), s, rep, o)
	if !errors.Is(err, ErrStopped) || len(p.Problems) != 0 || len(f.alters) != 0 {
		t.Fatalf("run = %+v, %v", p, err)
	}
}

func TestHangingRuntimeEndsTheRun(t *testing.T) {
	f := newFakePG(17)
	s := open(t, f)
	rep, err := Check(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.readLimit = 10 * time.Millisecond
	o := options()
	o.IndexTimeout = 10 * time.Millisecond
	f.hang = func(ctx context.Context) { <-ctx.Done() }
	if _, err := Rebuild(t.Context(), s, rep, o); !errors.Is(err, context.DeadlineExceeded) || len(f.alters) != 0 {
		t.Fatalf("run = %v", err)
	}
}

// A volume made on Alpine lists no system collation, so Postgres cannot name the library it runs with.
func TestRebuildRecordsLibraryOfAlpineVolume(t *testing.T) {
	for _, major := range []int{14, 17} {
		f := newFakePG(major)
		f.glibc, f.facts.Recorded, f.facts.Libc = "2.41", "", ""
		if major < 15 {
			f.facts.Actual = ""
		}
		s := open(t, f)
		rep, err := Check(t.Context(), s, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Rebuild(t.Context(), s, rep, options())
		if err != nil || len(p.Accepted) != 1 || f.facts.Marker != "glibc 2.41" {
			t.Errorf("%d: run = %+v, %v, marker %q", major, p, err, f.facts.Marker)
		}
	}
}
