package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestNormalizeExcludes(t *testing.T) {
	got, err := NormalizeExcludes([]string{" /cache/ ", "./cache", "", "logs/*.log", "*/thumbs", "my folder"})
	if want := []string{"cache", "logs/*.log", "*/thumbs", "my folder"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v want %q", got, err, want)
	}
	for _, bad := range []string{
		"..", "../x", "a/../b", "a//b", "a/./b", "/", ".", "*", "*/*", "a/**", "a\nb", "a\x00b", "a\x1bb", "\xff",
		"$(id)", "a;b", "`id`", "a|b", "a&b", "a'b", `a"b`, `a\b`, "[ab]", "a?", "{a,b}", "!a", "a>b", strings.Repeat("x", maxExcludeLength+1),
	} {
		if out, err := NormalizeExcludes([]string{bad}); err == nil {
			t.Errorf("%q was accepted as %q", bad, out)
		}
	}
	many := make([]string, MaxVolumeExcludes+1)
	for i := range many {
		many[i] = "d" + strings.Repeat("x", i)
	}
	if _, err := NormalizeExcludes(many); err == nil {
		t.Error("more paths than the limit were accepted")
	}
}

func TestExcludeMatchIsAnchored(t *testing.T) {
	for _, c := range []struct {
		pattern, rel string
		want         bool
	}{
		{"cache", "cache/a/b", true},
		{"cache", "cache", true},
		{"cache", "data/cache/a", false},
		{"cache", "cachex", false},
		{"logs/*.log", "logs/a.log", true},
		{"logs/*.log", "logs/old/a.log", false},
		{"*/thumbs", "u1/thumbs/x.jpg", true},
	} {
		if got := excludeMatch(c.pattern, c.rel); got != c.want {
			t.Errorf("excludeMatch(%q, %q) = %v", c.pattern, c.rel, got)
		}
	}
}

func TestRunVolumeBackup_UserExcludes(t *testing.T) {
	ctx := context.Background()
	e := newVolTestEnv(t, Opts{})
	arch := &excludingArchiver{}
	e.runner.VolumeArchiver = arch
	e.runner.ArchiveExcludes = func(context.Context, string, string) ([]string, error) { return []string{"certs/*.key"}, nil }
	run := func(id string) error {
		return e.runner.RunVolumeBackup(ctx, id, "web", "data", "app-web-data", "bkt_test", "")
	}
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{Excludes: []string{"cache"}}
	_ = run("bkh_1")
	if want := []string{"certs/*.key", "./cache"}; !reflect.DeepEqual(arch.got, want) {
		t.Fatalf("tar excludes = %q want %q", arch.got, want)
	}
	if !reflect.DeepEqual(e.hist.excludes["bkh_1"], []string{"cache"}) {
		t.Fatalf("recorded = %q", e.hist.excludes["bkh_1"])
	}

	arch.got = nil
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{Excludes: []string{"../etc"}}
	if err := run("bkh_2"); err == nil || arch.got != nil || e.hist.rows["bkh_2"].Status != store.BackupStatusFailed {
		t.Fatalf("a tampered row must fail before archiving: err = %v args = %q", err, arch.got)
	}

	e.runner.VolumeArchiver = &plainArchiver{}
	e.runner.ArchiveExcludes = nil
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{Excludes: []string{"cache"}}
	if err := run("bkh_3"); !errors.Is(err, errCannotExclude) {
		t.Fatalf("an archiver that cannot exclude = %v", err)
	}
}

func TestRunVolumeBackup_WithoutUserExcludesKeepsProtectedFilesOut(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	arch := &excludingArchiver{}
	e.runner.VolumeArchiver = arch
	e.runner.ArchiveExcludes = func(context.Context, string, string) ([]string, error) { return []string{"certs/*.key"}, nil }
	e.hist.policies["web/data"] = store.VolumeBackupPolicy{Excludes: []string{"cache"}}
	_ = e.runner.RunVolumeBackup(WithoutUserExcludes(context.Background()), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	if want := []string{"certs/*.key"}; !reflect.DeepEqual(arch.got, want) {
		t.Fatalf("tar excludes = %q want %q", arch.got, want)
	}
	if got := e.hist.excludes["bkh_1"]; len(got) != 0 {
		t.Fatalf("recorded = %q, want none", got)
	}
}

func TestVolumeEmpty(t *testing.T) {
	list := func(exists bool, exit int, records ...string) *listRuntime {
		return &listRuntime{fakeVolumeRuntime: &fakeVolumeRuntime{}, exists: exists, records: records, exit: exit}
	}
	for name, c := range map[string]struct {
		rt      docker.Runtime
		want    bool
		wantErr bool
	}{
		"missing":       {rt: list(false, 0), want: true},
		"no files":      {rt: list(true, 0), want: true},
		"one file":      {rt: list(true, 0, "81a4 3 1 /vol/a")},
		"files moving":  {rt: list(true, 1)},
		"cannot list":   {rt: list(true, 127), wantErr: true},
		"cannot answer": {rt: &fakeVolumeRuntime{}, wantErr: true},
	} {
		got, err := VolumeEmpty(context.Background(), c.rt, "v")
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%s: VolumeEmpty() = %v, %v", name, got, err)
		}
	}
}

func TestNodeArchiverPassesExcludes(t *testing.T) {
	rt := &fakeVolumeRuntime{}
	rc, err := opsArchiver{ops: NewLocalVolumeOps(rt)}.ArchiveExcluding(context.Background(), "v", tarExcludes([]string{"cache"}))
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if !strings.Contains(strings.Join(rt.gotExecCmd, " "), "--exclude=./cache -C "+volumeMountPath) {
		t.Fatalf("cmd = %q", rt.gotExecCmd)
	}
	if got := resticExcludes([]string{"cache"}); got[0] != volumeMountPath+"/cache" {
		t.Fatalf("restic exclude = %q", got)
	}
}

// listRuntime answers the listing command with records that carry the marker it was given.
type listRuntime struct {
	*fakeVolumeRuntime
	exists  bool
	records []string
	exit    int
}

func (l *listRuntime) VolumeExists(context.Context, string) (bool, error) { return l.exists, nil }

func (l *listRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	marker := ""
	for i, a := range cmd {
		if a == "-c" {
			marker, _, _ = strings.Cut(cmd[i+1], " ")
		}
	}
	var b strings.Builder
	for _, r := range l.records {
		b.WriteString(marker + " " + r + "\n")
	}
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, b.String())
		if l.exit != 0 {
			_ = pw.CloseWithError(&docker.ExecExitError{ExitCode: l.exit})
			return
		}
		_ = pw.Close()
	}()
	return pr, nil
}

func previewTar(t *testing.T, hdrs ...tar.Header) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range hdrs {
		h.Mode = 0o644
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(make([]byte, h.Size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestVolumeRestorePreview(t *testing.T) {
	ctx := context.Background()
	at := time.Unix(1000, 0)
	rt := &listRuntime{fakeVolumeRuntime: &fakeVolumeRuntime{}, exists: true, records: []string{
		"81a4 3 1000 /vol/same", "81a4 3 2000 /vol/changed", "81a4 7 1000 /vol/cache/x",
		"81a4 1 1000 /vol/new\nline 81a4 9 9 /vol/fake", "a1ff 4 1000 /vol/link",
	}}
	live, err := ListVolume(ctx, rt, "v", 100)
	if err != nil || live.Incomplete || len(live.files) != 5 {
		t.Fatalf("listing = %+v, %v", live, err)
	}
	if !rt.gotCreateSpec.Volumes[0].ReadOnly || rt.removeCalls != 1 {
		t.Fatal("the helper must be read only and removed")
	}
	backup := previewTar(t,
		tar.Header{Name: "./", Typeflag: tar.TypeDir, ModTime: at},
		tar.Header{Name: "./same", Typeflag: tar.TypeReg, Size: 3, ModTime: at},
		tar.Header{Name: "./changed", Typeflag: tar.TypeReg, Size: 3, ModTime: at},
		tar.Header{Name: "./link", Typeflag: tar.TypeSymlink, Linkname: "same", ModTime: at},
		tar.Header{Name: "../../gone", Typeflag: tar.TypeReg, Size: 5, ModTime: at},
	)
	raw := backup.Bytes()
	p, err := PreviewVolumeRestore(live, bytes.NewReader(raw), []string{"cache"}, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	if p.Unchanged.Files != 2 || p.Overwrite != (FileTotals{1, 3}) || p.Add != (FileTotals{1, 5}) || p.Delete != (FileTotals{2, 8}) || p.LeftOut != (FileTotals{1, 7}) {
		t.Fatalf("totals = %+v", p)
	}
	if !p.Truncated || len(p.Changes) != 3 || p.Changes[0] != (RestoreChange{Path: "cache/x", Change: RestoreChangeDelete, SizeBytes: 7, LeftOut: true}) || p.Changes[2].Path != "gone" {
		t.Fatalf("changes = %+v", p.Changes)
	}

	if _, err := PreviewVolumeRestore(live, bytes.NewReader(raw[:1300]), nil, 100, 1); err == nil {
		t.Error("a cut backup must fail, not look like deletes")
	}
	if _, err := PreviewVolumeRestore(live, strings.NewReader("SQLite format 3"), nil, 100, 1); !errors.Is(err, ErrNotVolumeArchive) {
		t.Errorf("a database copy = %v", err)
	}
	if _, err := PreviewVolumeRestore(live, bytes.NewReader(raw), nil, 2, 1); !errors.Is(err, ErrTooManyFiles) {
		t.Errorf("over the cap = %v", err)
	}
	if c := CheckExcludes(live, []string{"cache", "nope"}); c.Total.Files != 5 || c.Excluded != (FileTotals{1, 7}) || c.Rules[1].Files != 0 {
		t.Errorf("check = %+v", c)
	}
}

func TestListVolume_EdgeStates(t *testing.T) {
	ctx := context.Background()
	missing := &listRuntime{fakeVolumeRuntime: &fakeVolumeRuntime{}}
	if l, err := ListVolume(ctx, missing, "v", 10); err != nil || len(l.files) != 0 || missing.createCalls != 0 {
		t.Fatalf("a missing volume must not be mounted: %v creates = %d", err, missing.createCalls)
	}
	if _, err := ListVolume(ctx, &fakeVolumeRuntime{}, "v", 10); !errors.Is(err, ErrVolumeUnchecked) {
		t.Fatalf("a node that cannot check = %v", err)
	}
	busy := &listRuntime{fakeVolumeRuntime: &fakeVolumeRuntime{}, exists: true, records: []string{"81a4 3 1 /vol/a"}, exit: 1}
	if l, err := ListVolume(ctx, busy, "v", 10); err != nil || !l.Incomplete || len(l.files) != 1 {
		t.Fatalf("vanished file = %+v, %v", l, err)
	}
	busy.exit = 127
	if _, err := ListVolume(ctx, busy, "v", 10); err == nil {
		t.Fatal("a listing that could not run must fail")
	}
	if _, err := ListVolume(ctx, &listRuntime{fakeVolumeRuntime: &fakeVolumeRuntime{}, exists: true, records: []string{"81a4 1 1 /vol/a", "81a4 1 1 /vol/b"}}, "v", 1); !errors.Is(err, ErrTooManyFiles) {
		t.Fatalf("over the cap = %v", err)
	}
}
