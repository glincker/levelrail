package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type emptyMarkingStore struct {
	*fakeHistoryStore
	marked []string
}

func (s *emptyMarkingStore) SetBackupEmpty(_ context.Context, id string) error {
	s.marked = append(s.marked, id)
	return nil
}

type checkedArchiver struct {
	fakeVolumeArchiver
	exists bool
}

func (a *checkedArchiver) CheckVolume(context.Context, string) (bool, bool, error) {
	return a.exists, true, nil
}

func tarOf(t *testing.T, files ...string) string {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, name := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestRunVolumeBackup_EmptyAndMissing(t *testing.T) {
	cases := []struct {
		name       string
		exists     bool
		files      []string
		wantErr    error
		wantStatus string
		wantEmpty  bool
	}{
		{name: "missing volume fails without being mounted", wantErr: ErrVolumeMissing, wantStatus: store.BackupStatusFailed},
		{name: "volume with no files is labelled", exists: true, wantStatus: store.BackupStatusSucceeded, wantEmpty: true},
		{name: "volume with a file is not labelled", exists: true, files: []string{"a"}, wantStatus: store.BackupStatusSucceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hs := &emptyMarkingStore{fakeHistoryStore: &fakeHistoryStore{targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()}}}
			archiver := &checkedArchiver{fakeVolumeArchiver: fakeVolumeArchiver{content: tarOf(t, tc.files...)}, exists: tc.exists}
			r := &Runner{Store: hs, Secrets: newTestSecrets(), VolumeArchiver: archiver, Uploader: &fakeUploader{}}

			err := r.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if len(hs.finished) != 1 || hs.finished[0].status != tc.wantStatus {
				t.Fatalf("finished = %+v, want %s", hs.finished, tc.wantStatus)
			}
			if got := len(hs.marked) == 1; got != tc.wantEmpty {
				t.Errorf("marked empty = %v, want %v", got, tc.wantEmpty)
			}
			if !tc.exists && archiver.gotVolumeName != "" {
				t.Error("a missing volume was mounted, which creates it")
			}
		})
	}
}

func TestRetention_EmptyNeverPushesOutReal(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	items := []RetentionItem{
		{ID: "real", At: day(1)},
		{ID: "empty1", At: day(2), Empty: true},
		{ID: "empty2", At: day(3), Empty: true},
	}
	if got := ExpiredByPolicy(items, RetentionPolicy{Daily: 1}); !slices.Equal(got, []string{"empty1"}) {
		t.Errorf("policy expired = %v, want only empty1", got)
	}

	var rows []store.BackupObjectRow
	for _, it := range items {
		rows = append(rows, store.BackupObjectRow{HistoryID: it.ID, Kind: store.BackupObjectVolume, StartedAt: it.At.Format(time.RFC3339), Empty: it.Empty})
	}
	for _, d := range planResource(rows, RetentionPolicy{}, 1, day(10).Format(time.RFC3339)) {
		if d.row.HistoryID == "real" && d.stays == "" {
			t.Error("preview would delete the only backup with files")
		}
	}
}
