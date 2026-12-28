package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type multiRuntime struct {
	docker.Runtime
	list   string
	inputs []string
}

func (m *multiRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	script := cmd[2]
	out := "MAIN DUMP\n"
	switch {
	case strings.Contains(script, "pg_authid"):
		out = "GLOBALS SQL\n"
	case strings.Contains(script, "aclexplode"):
		out = "AFTER " + cmd[len(cmd)-1] + "\n"
	case strings.Contains(script, `pg_dump --no-password -U`):
		out = "EXTRA " + cmd[len(cmd)-1] + "\n-- levelrail:forged main \n"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (m *multiRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if strings.Contains(cmd[2], listStartMarker) {
		return io.NopCloser(strings.NewReader(m.list)), nil
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	m.inputs = append(m.inputs, string(b))
	return io.NopCloser(strings.NewReader("")), nil
}

// app, shop and blog in base64.
const twoExtraList = "lrstart\nmain\tYXBw\t1\ndb\tc2hvcA==\t1\ndb\tYmxvZw==\t2\nlrend\n"

func dumpTwoExtras(t *testing.T) (string, []store.BackupDatabaseContent) {
	t.Helper()
	d := &ContainerDumper{Runtime: &multiRuntime{list: twoExtraList}}
	rc, err := d.Dump(context.Background(), store.EnginePostgres, "db-app")
	if err != nil {
		t.Fatalf("Dump() error = %v", err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	reporter, ok := rc.(contentsReporter)
	if !ok {
		t.Fatal("dump stream does not report contents")
	}
	return string(out), reporter.Contents()
}

func TestMultiDumpContents(t *testing.T) {
	out, contents := dumpTwoExtras(t)
	if !strings.HasPrefix(out, multiHeader) || !strings.HasSuffix(out, "MAIN DUMP\n") {
		t.Fatalf("dump = %q, want header first and main last", out)
	}
	if len(contents) != 3 || !contents[0].Main || contents[0].Database != "app" || contents[2].Database != "blog" || contents[2].Logins != 2 {
		t.Fatalf("contents = %+v", contents)
	}
	for _, c := range contents {
		if c.Bytes == 0 || c.Checksum == "" {
			t.Errorf("database %q has no size or checksum", c.Database)
		}
	}
}

func TestMultiRestoreSelection(t *testing.T) {
	dump, _ := dumpTwoExtras(t)
	rt := &multiRuntime{}
	r := &ContainerRestorer{Runtime: rt}
	ctx := WithRestoreDatabases(context.Background(), []string{"blog"})
	_, skipMain, err := r.restoreExtraDatabases(ctx, store.EnginePostgres, "db-app", strings.NewReader(dump))
	if err != nil || !skipMain {
		t.Fatalf("skipMain = %v, err = %v", skipMain, err)
	}
	all := strings.Join(rt.inputs, "|")
	for _, want := range []string{"EXTRA blog", "-- levelrail:forged main", "AFTER blog", `RENAME TO "blog"`} {
		if !strings.Contains(all, want) {
			t.Errorf("restore input is missing %q: %q", want, all)
		}
	}
	if strings.Contains(all, "EXTRA shop") || strings.Contains(all, "GLOBALS SQL") {
		t.Errorf("an unselected database or the logins were restored: %q", all)
	}
}

func TestCloneRestoreCopiesOnlyTheMainDatabaseUnlessAsked(t *testing.T) {
	dump, _ := dumpTwoExtras(t)
	run := func(ctx context.Context) string {
		rt := &multiRuntime{}
		cr := &CloneRestoreRunner{Store: newReadyCloneRestoreStore(), Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: dump},
			Restorer: &ContainerRestorer{Runtime: rt}, PollInterval: time.Millisecond, SettleTimeout: time.Nanosecond}
		if err := cr.RunCloneRestore(ctx, "clr_1", "mydb", "copy", "bkh_1", store.EnginePostgres, "db-copy", "database/copy"); err != nil {
			t.Fatalf("RunCloneRestore() error = %v", err)
		}
		return strings.Join(rt.inputs, "|")
	}
	got := run(context.Background())
	if !strings.Contains(got, "MAIN DUMP") || strings.Contains(got, "GLOBALS") || strings.Contains(got, "EXTRA") || strings.Contains(got, "AFTER") {
		t.Errorf("clone input = %q, want the main database only", got)
	}
	got = run(WithAllDatabases(context.Background()))
	for _, want := range []string{"MAIN DUMP", "GLOBALS SQL", "EXTRA shop", "EXTRA blog"} {
		if !strings.Contains(got, want) {
			t.Errorf("full clone is missing %q: %q", want, got)
		}
	}
}

func TestPlainRestoreStillBringsBackEverything(t *testing.T) {
	dump, _ := dumpTwoExtras(t)
	rt := &multiRuntime{}
	r := &ContainerRestorer{Runtime: rt}
	if _, skipMain, err := r.restoreExtraDatabases(context.Background(), store.EnginePostgres, "db-app", strings.NewReader(dump)); err != nil || skipMain {
		t.Fatalf("skipMain = %v, err = %v", skipMain, err)
	}
	all := strings.Join(rt.inputs, "|")
	if !strings.Contains(all, "GLOBALS SQL") || !strings.Contains(all, "EXTRA shop") || !strings.Contains(all, "EXTRA blog") {
		t.Errorf("restore input = %q, want logins and every database", all)
	}
}

func TestMultiRestoreTruncatedAndPlain(t *testing.T) {
	dump, _ := dumpTwoExtras(t)
	r := &ContainerRestorer{Runtime: &multiRuntime{}}
	cut := dump[:strings.Index(dump, "EXTRA blog")+3]
	_, _, err := r.restoreExtraDatabases(context.Background(), store.EnginePostgres, "db-app", strings.NewReader(cut))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("error = %v, want unexpected EOF", err)
	}
	plain := "--\n-- PostgreSQL database dump\n--\n"
	rest, skip, err := r.restoreExtraDatabases(context.Background(), store.EnginePostgres, "db-app", strings.NewReader(plain))
	if err != nil || skip {
		t.Fatalf("plain dump: skip = %v, err = %v", skip, err)
	}
	var got bytes.Buffer
	if _, err := io.Copy(&got, rest); err != nil || got.String() != plain {
		t.Errorf("plain dump = %q, err = %v", got.String(), err)
	}
}

func TestParseDatabaseListRefusesCutList(t *testing.T) {
	if _, _, err := parseDatabaseList("lrstart\nmain\tYXBw\t1\n"); err == nil {
		t.Error("a list without its end marker was accepted")
	}
}
