package api

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type readCheckTester struct {
	fakeBackupTargetTester
	checked []string
}

func (f *readCheckTester) CheckTarget(_ context.Context, id string) (bool, error) {
	f.checked = append(f.checked, id)
	return true, nil
}

func TestCloudTokenWatchOnlyReads(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	tester := &readCheckTester{}
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), db, WithBackupTargetTester(tester))
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{
		ID: "bt1", Name: "drive", Provider: "aws", Endpoint: backup.CloudGDrive + "+https://example.com", Bucket: "b",
	}); err != nil {
		t.Fatal(err)
	}
	rt.probeCloudTokens(context.Background())
	if len(tester.calls) != 0 || len(tester.checked) != 1 {
		t.Errorf("write tests = %v, read checks = %v", tester.calls, tester.checked)
	}
}
