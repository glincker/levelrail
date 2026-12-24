//go:build !windows

package offlinedrive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDevice puts opened drive folders on another disk than everything else.
func fakeDevice(info os.FileInfo) (uint64, bool) {
	if info.Name() == "." {
		return 2, true
	}
	return 1, true
}

func testSyncer(t *testing.T, dir string, notices *[]string, body string) (*Syncer, *time.Time) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sum := sha256.Sum256([]byte("dump"))
	ids := []string{}
	if m, err := readMarkerAt(dir); err == nil {
		ids = append(ids, m.ID)
	}
	s := &Syncer{
		Settings: func(context.Context) Settings {
			return Settings{Path: dir, MaxAge: 24 * time.Hour, UnseenAfter: 48 * time.Hour, NotifyInterval: time.Hour,
				DriveIDs: ids, RetryBackoff: time.Minute, RetryBackoffMax: time.Hour, FailureNotice: 2}
		},
		Backups: func(context.Context) ([]Item, error) {
			return []Item{{Finished: now.Add(-time.Minute), Manifest: Manifest{HistoryID: "b1", ObjectKey: "db/b1.zst.age", Codec: codecSealed, SizeBytes: 4, ChecksumSHA256: hex.EncodeToString(sum[:]), FinishedAt: "2026-01-01T00:00:00Z"}}}, nil
		},
		Fetch: func(context.Context, string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(body)), nil
		},
		Notify:    func(_ context.Context, text string) error { *notices = append(*notices, text); return nil },
		StateFile: filepath.Join(t.TempDir(), "state.json"),
		Device:    fakeDevice,
	}
	s.Now = func() time.Time { return now }
	return s, &now
}

func TestDetectAbsentDriveNeverWritesAndReminds(t *testing.T) {
	dir := t.TempDir()
	var notices []string
	s, now := testSyncer(t, dir, &notices, "dump")
	for range 2 {
		res, err := s.RunOnce(context.Background())
		if err != nil || res.Present {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		*now = now.Add(72 * time.Hour)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("wrote into a folder without a marker: %v", entries)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "not seen for 3 days") {
		t.Fatalf("notices = %v", notices)
	}
}

func TestInitRefusesSameDiskAndKeepsMarker(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, []string{t.TempDir()}, nil, time.Now()); !errors.Is(err, ErrSameDisk) {
		t.Fatalf("err = %v, want same disk refusal", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("refused init wrote: %v", entries)
	}
	first, created, err := Init(dir, nil, fakeDevice, time.Now())
	if err != nil || !created {
		t.Fatalf("init: %v created=%v", err, created)
	}
	again, created, err := Init(dir, nil, fakeDevice, time.Now())
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second init replaced the marker: %v %v", created, err)
	}
}

func TestCopyIsCheckedAndNotRepeated(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, nil, fakeDevice, time.Now()); err != nil {
		t.Fatal(err)
	}
	var notices []string
	s, now := testSyncer(t, dir, &notices, "dump")
	res, err := s.RunOnce(context.Background())
	if err != nil || res.Copied != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	*now = now.Add(2 * time.Hour)
	res, err = s.RunOnce(context.Background())
	if err != nil || res.Copied != 0 || res.Already != 1 || len(notices) != 1 {
		t.Fatalf("res=%+v err=%v notices=%v", res, err, notices)
	}
	d, err := Open(dir, nil, fakeDevice)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if inv, err := d.Inventory(); err != nil || inv.Copies != 1 || inv.Bytes != 4 {
		t.Fatalf("inventory=%+v err=%v", inv, err)
	}
}

func TestBadCopyIsRefusedAndExistingFileKept(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, nil, fakeDevice, time.Now()); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, BackupsDir, "db", "b1.zst.age")
	var notices []string
	s, now := testSyncer(t, dir, &notices, "du")
	res, err := s.RunOnce(context.Background())
	if err == nil || res.Failed != 1 || len(notices) != 0 {
		t.Fatalf("short copy accepted: res=%+v err=%v notices=%v", res, err, notices)
	}
	if _, err := os.Stat(final); !os.IsNotExist(err) {
		t.Fatalf("bad copy got the final name: %v", err)
	}
	if _, err := os.Stat(final + partialSuffix); !os.IsNotExist(err) {
		t.Fatalf("partial file left behind: %v", err)
	}
	*now = now.Add(time.Hour)
	if err := os.WriteFile(final, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err = s.RunOnce(context.Background()); err == nil || res.Failed != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got, _ := fs.ReadFile(os.DirFS(dir), BackupsDir+"/db/b1.zst.age"); string(got) != "mine" {
		t.Fatalf("existing file was overwritten: %q", got)
	}
}
