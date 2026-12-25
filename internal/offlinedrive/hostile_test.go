//go:build !windows

package offlinedrive

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func readMarkerAt(dir string) (Marker, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Marker{}, err
	}
	defer func() { _ = root.Close() }()
	return readMarker(root)
}

func markedDrive(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, _, err := Init(dir, nil, fakeDevice, time.Now()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPlantedPartialIsNotWrittenThrough(t *testing.T) {
	for name, plant := range map[string]func(dir, part string) error{
		"pipe": func(_, part string) error { return syscall.Mkfifo(part, 0o600) },
		"link": func(dir, part string) error {
			if err := os.WriteFile(filepath.Join(dir, "victim"), []byte("keep"), 0o600); err != nil {
				return err
			}
			return os.Symlink("../../victim", part)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := markedDrive(t)
			sub := filepath.Join(dir, BackupsDir, "db")
			if err := os.MkdirAll(sub, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := plant(dir, filepath.Join(sub, "b1.zst.age"+partialSuffix)); err != nil {
				t.Fatal(err)
			}
			var notices []string
			s, _ := testSyncer(t, dir, &notices, "dump")
			if res, err := s.RunOnce(context.Background()); err != nil || res.Copied != 1 {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if got, err := fs.ReadFile(os.DirFS(dir), "victim"); err == nil && string(got) != "keep" {
				t.Fatalf("wrote through a link: %q", got)
			}
		})
	}
}

func TestMarkerAndManifestReadsAreBounded(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, MarkerName)
	if err := syscall.Mkfifo(marker, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, nil, fakeDevice); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("pipe marker: %v", err)
	}
	if err := errors.Join(os.Remove(marker), os.WriteFile(marker, make([]byte, maxMetaBytes+1), 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, nil, fakeDevice); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("huge marker: %v", err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestFailuresBackOffAndNotifyOnce(t *testing.T) {
	var notices []string
	s, now := testSyncer(t, markedDrive(t), &notices, "dump")
	fetches := 0
	s.Fetch = func(context.Context, string) (io.ReadCloser, error) {
		fetches++
		return nil, errors.New("source gone")
	}
	run := func(wait time.Duration) Result {
		*now = now.Add(wait)
		res, _ := s.RunOnce(context.Background())
		return res
	}
	run(0)
	if res := run(time.Second); res.Waiting != 1 || fetches != 1 {
		t.Fatalf("retried before the backoff: %+v fetches=%d", res, fetches)
	}
	run(time.Minute)
	run(2 * time.Hour)
	run(2 * time.Hour)
	if fetches != 4 || len(notices) != 1 || !strings.Contains(notices[0], "keep failing") {
		t.Fatalf("fetches=%d notices=%v", fetches, notices)
	}
}

func TestFullAndTooLargeAreNotRetriedBlindly(t *testing.T) {
	for name, errno := range map[string]syscall.Errno{"full": syscall.ENOSPC, "too large": syscall.EFBIG} {
		t.Run(name, func(t *testing.T) {
			var notices []string
			s, now := testSyncer(t, markedDrive(t), &notices, "dump")
			fetches := 0
			s.Fetch = func(context.Context, string) (io.ReadCloser, error) {
				fetches++
				return io.NopCloser(errReader{errno}), nil
			}
			res, _ := s.RunOnce(context.Background())
			*now = now.Add(time.Second)
			waiting, _ := s.RunOnce(context.Background())
			if fetches != 1 || waiting.Full != res.Full {
				t.Fatalf("rewritten before the backoff: %+v fetches=%d", waiting, fetches)
			}
			*now = now.Add(5 * time.Hour)
			_, _ = s.RunOnce(context.Background())
			want := 1
			if errno == syscall.ENOSPC {
				want = 2
			}
			if fetches != want || (errno == syscall.ENOSPC) != res.Full || len(notices) != 1 {
				t.Fatalf("res=%+v fetches=%d notices=%v", res, fetches, notices)
			}
		})
	}
}

func TestStalePartialIsRemoved(t *testing.T) {
	dir := markedDrive(t)
	stale := filepath.Join(dir, BackupsDir, "old"+partialSuffix)
	if err := errors.Join(os.MkdirAll(filepath.Dir(stale), 0o700), os.WriteFile(stale, []byte("x"), 0o600)); err != nil {
		t.Fatal(err)
	}
	var notices []string
	s, _ := testSyncer(t, dir, &notices, "dump")
	if _, err := s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale partial kept: %v", err)
	}
}

func TestMarkedFolderThatIsNotAMountIsReported(t *testing.T) {
	dir := markedDrive(t)
	var notices []string
	s, _ := testSyncer(t, dir, &notices, "dump")
	s.Device = func(os.FileInfo) (uint64, bool) { return 1, true }
	for range 2 {
		if _, err := s.RunOnce(context.Background()); !errors.Is(err, ErrSameDisk) {
			t.Fatalf("err = %v", err)
		}
	}
	if len(notices) != 1 {
		t.Fatalf("notices = %v", notices)
	}
}

func TestUnapprovedDriveAndPlainDumpsGetNothing(t *testing.T) {
	var notices []string
	s, _ := testSyncer(t, t.TempDir(), &notices, "dump")
	dir := markedDrive(t)
	unapproved := s.Settings(context.Background())
	unapproved.Path = dir
	s.Settings = func(context.Context) Settings { return unapproved }
	if _, err := s.RunOnce(context.Background()); !errors.Is(err, ErrUnknownDrive) {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("wrote to an unapproved drive: %v", entries)
	}

	notices = nil
	s, _ = testSyncer(t, markedDrive(t), &notices, "dump")
	list := s.Backups
	s.Backups = func(ctx context.Context) ([]Item, error) {
		items, err := list(ctx)
		items[0].Manifest.Codec = "zstd"
		return items, err
	}
	res, err := s.RunOnce(context.Background())
	if err != nil || res.Copied != 0 || res.Unencrypted != 1 || len(notices) != 1 {
		t.Fatalf("res=%+v err=%v notices=%v", res, err, notices)
	}
}

func TestStuckPartialDoesNotStopThePass(t *testing.T) {
	dir := markedDrive(t)
	locked := filepath.Join(dir, BackupsDir, "locked")
	if err := errors.Join(os.MkdirAll(locked, 0o700), os.WriteFile(filepath.Join(locked, "x"+partialSuffix), nil, 0o600), os.Chmod(locked, 0o500)); err != nil { //nolint:gosec // test dir
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // test dir
	var notices []string
	s, _ := testSyncer(t, dir, &notices, "dump")
	if res, err := s.RunOnce(context.Background()); err != nil || res.Copied != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRepeatedPassFailureNotifiesOnce(t *testing.T) {
	var notices []string
	s, now := testSyncer(t, markedDrive(t), &notices, "dump")
	s.Backups = func(context.Context) ([]Item, error) { return nil, errors.New("database is locked") }
	for range 4 {
		if _, err := s.RunOnce(context.Background()); err == nil {
			t.Fatal("want an error")
		}
		*now = now.Add(2 * time.Hour)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "keeps failing") {
		t.Fatalf("notices = %v", notices)
	}
}
