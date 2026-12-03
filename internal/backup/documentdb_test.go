package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDocumentDBBackupsSupported(t *testing.T) {
	if !store.EngineSupportsBackups(store.EngineDocumentDB) {
		t.Fatal("documentdb must support backups")
	}
}

// testArchive builds a gzip archive in mongodump's framing, one namespace per database.
func testArchive(t *testing.T, dbs ...string) []byte {
	t.Helper()
	doc := func(elements ...[]byte) []byte {
		body := append(bytes.Join(elements, nil), 0)
		return append(binary.LittleEndian.AppendUint32(nil, uint32(len(body)+4)), body...) //nolint:gosec // G115: tiny test data
	}
	str := func(k, v string) []byte {
		out := append([]byte("\x02"+k+"\x00"), binary.LittleEndian.AppendUint32(nil, uint32(len(v)+1))...) //nolint:gosec // G115: tiny test data
		return append(out, v+"\x00"...)
	}
	eof := func(v byte) []byte { return append([]byte("\x08EOF\x00"), v) }
	body := slices.Concat(mongoArchiveMagic, doc(str("version", "0.1")))
	for _, db := range dbs {
		body = append(body, doc(str("db", db), str("collection", "items"))...)
	}
	body = append(body, mongoArchiveTerminator...)
	for _, db := range dbs {
		ns := []byte(nil)
		ns = append(ns, doc(str("db", db), str("collection", "items"), eof(0))...)
		ns = append(ns, doc(str("v", "secret"))...)
		ns = append(ns, mongoArchiveTerminator...)
		ns = append(ns, doc(str("db", db), str("collection", "items"), eof(1))...)
		body = slices.Concat(body, ns, mongoArchiveTerminator)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDocumentDBArchiveCheck(t *testing.T) {
	full := testArchive(t, "shop", "admin", "app")
	var junk bytes.Buffer
	zw := gzip.NewWriter(&junk)
	_, _ = zw.Write(slices.Concat(mongoArchiveMagic, bytes.Repeat([]byte("x"), 4096), mongoArchiveTerminator))
	_ = zw.Close()
	tests := []struct {
		name string
		in   []byte
		ok   bool
	}{
		{"complete", full, true},
		{"truncated", full[:len(full)-6], false},
		{"good framing, damaged inside", junk.Bytes(), false},
		{"not gzip", []byte("plain"), false},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		c := newDocumentDBArchiveCheck()
		if _, err := c.Write(tt.in); err != nil {
			t.Fatal(err)
		}
		err := c.result()
		if (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok %v", tt.name, err, tt.ok)
		}
		if tt.ok && !slices.Equal(c.dbs, []string{"app", "shop"}) {
			t.Errorf("dbs = %v", c.dbs)
		}
	}
}

func TestDocumentDBDropOnlyNamedDatabases(t *testing.T) {
	js, err := documentDBDropScript([]string{"shop"})
	if err != nil || !strings.Contains(js, `for(const n of ["shop"])`) {
		t.Errorf("script = %q, err = %v", js, err)
	}
}

func TestDocumentDBErrorRedaction(t *testing.T) {
	tool := &documentDBTool{password: "hunter22"}
	err := tool.scrub(errors.New("E11000 duplicate key error index: email_1 dup key: { email: \"a@b.c\" }\npw hunter22"))
	if msg := err.Error(); strings.Contains(msg, "a@b.c") || strings.Contains(msg, "hunter22") || !strings.Contains(msg, "email_1") {
		t.Errorf("msg = %q", msg)
	}
}

func TestRestoreLock(t *testing.T) {
	ctx, release, err := LockRestore(context.Background(), "db-lock")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := LockRestore(context.Background(), "db-lock"); !errors.Is(err, ErrRestoreInProgress) {
		t.Errorf("second lock err = %v", err)
	}
	if err := (&ContainerRestorer{}).Restore(context.Background(), store.EnginePostgres, "db-lock", nil); !errors.Is(err, ErrRestoreInProgress) {
		t.Errorf("restorer err = %v", err)
	}
	_, nested, err := LockRestore(ctx, "db-lock")
	if err != nil {
		t.Fatalf("nested lock: %v", err)
	}
	nested()
	release()
	_, again, err := LockRestore(context.Background(), "db-lock")
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again()
}

type toolSweepRuntime struct {
	docker.Runtime
	list    []docker.ContainerState
	removed []string
}

func (s *toolSweepRuntime) ListByPrefix(_ context.Context, prefix string) (out []docker.ContainerState, err error) {
	for _, c := range s.list {
		if strings.HasPrefix(c.Name, prefix) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *toolSweepRuntime) Remove(_ context.Context, id string, _ bool) error {
	s.removed = append(s.removed, id)
	return nil
}

func TestSweepOrphans_ToolsAndLegacyLabel(t *testing.T) {
	tool := map[string]string{documentDBToolLabel: "db-x"}
	rt := &toolSweepRuntime{list: []docker.ContainerState{
		{ID: "orphan", Name: "dbtool-aa", Labels: tool},
		{ID: "busy", Name: "dbtool-bb", Labels: tool},
		{ID: "drilltool", Name: "drill-bkdAAAAAAAAAAAA-dbtool-cc", Labels: tool},
		{ID: "new", Name: "drill-bkdBBBBBBBBBBBB", Labels: map[string]string{drillScratchLabel: "1"}},
		{ID: "old", Name: "drill-bkdCCCCCCCCCCCC", Labels: map[string]string{legacyDrillScratchLabel: "1"}},
		{ID: "app", Name: "drill-webapp-1", Labels: map[string]string{legacyDrillScratchLabel: "1"}},
	}}
	defer trackTool("dbtool-bb")()
	n, err := (&DrillRunner{Runtime: rt}).SweepOrphans(context.Background())
	slices.Sort(rt.removed)
	if want := []string{"drilltool", "new", "old", "orphan"}; err != nil || n != 4 || !slices.Equal(rt.removed, want) {
		t.Errorf("n = %d, removed = %v, err = %v", n, rt.removed, err)
	}
	if !strings.HasPrefix(drillScratchLabel, "platform-reserved.") || !strings.Contains(DefaultDocumentDBToolImage, "@sha256:") {
		t.Error("drill label must be reserved and the tool image pinned by digest")
	}
}

func TestDocumentDBRestoreLog(t *testing.T) {
	tests := []struct {
		log string
		ok  bool
	}{
		{"10 document(s) restored successfully. 0 document(s) failed to restore.", true},
		{"0 document(s) restored successfully. 1101 document(s) failed to restore.", false},
		{"done", false},
	}
	for _, tt := range tests {
		if err := checkDocumentDBRestoreLog([]byte(tt.log)); (err == nil) != tt.ok {
			t.Errorf("%q: err = %v", tt.log, err)
		}
	}
}

func TestDocumentDBNamespaceArgs(t *testing.T) {
	if got := documentDBNamespaceArgs("src", "dst"); !slices.Equal(got, []string{"--nsFrom=src.*", "--nsTo=dst.*"}) {
		t.Errorf("remap = %v", got)
	}
	if got := documentDBNamespaceArgs("same", "same"); got != nil {
		t.Errorf("same name = %v", got)
	}
}

// toolFakeRuntime answers the credential, stage and count execs of a backup tool.
type toolFakeRuntime struct {
	docker.Runtime
	spec  docker.ContainerSpec
	execs []string
}

func (f *toolFakeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "db", Running: true}, nil
}

func (f *toolFakeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.spec = spec
	return "tool", nil
}
func (f *toolFakeRuntime) Start(context.Context, string) error        { return nil }
func (f *toolFakeRuntime) Remove(context.Context, string, bool) error { return nil }

func (f *toolFakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.execs = append(f.execs, cmd[0])
	if cmd[0] == "sh" {
		return io.NopCloser(strings.NewReader("admin\npw")), nil
	}
	return io.NopCloser(strings.NewReader(`{"shop.items":1}`)), nil
}

func TestDocumentDBDrillWithoutSummaryIsUnverified(t *testing.T) {
	rt := &toolFakeRuntime{}
	r := &DrillRunner{Runtime: rt}
	ctx := r.withDrillTool(context.Background(), "drill-bkdAAAAAAAAAAAA")
	n, verified, err := r.checkDocumentDBContent(ctx, "drill-bkdAAAAAAAAAAAA", "none")
	if err != nil || n != 1 || verified {
		t.Errorf("n = %d, verified = %v, err = %v", n, verified, err)
	}
	s := rt.spec
	if !strings.HasPrefix(s.Name, "drill-bkdAAAAAAAAAAAA-dbtool-") || s.Labels[drillScratchLabel] != "1" || s.PidsLimit <= 0 || s.Resources == nil || !s.AutoRemove || s.NetworkMode != "container:db" {
		t.Errorf("drill tool spec = %+v", s)
	}
}
