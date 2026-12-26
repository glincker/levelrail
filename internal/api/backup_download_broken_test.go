package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/glincker/levelrail/internal/store"
)

type brokenBackupDownloader struct{}

func (brokenBackupDownloader) Download(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(io.MultiReader(
		strings.NewReader(strings.Repeat("x", 64*1024)),
		iotest.ErrReader(errors.New("object store: connection reset")),
	)), nil
}

func TestHandleDownloadBackup_BrokenStreamFailsTheClient(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouterWithBackupDownloader(t, brokenBackupDownloader{})
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedBackupTargetForAPI(t, db)
	seedSucceededBackupForAPI(t, db, "main")

	srv := httptest.NewServer(rt.Handler())
	defer srv.Close()
	authed := authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main/backups/bkh_1/download", "")
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+authed.URL.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = authed.Header.Clone()

	res, err := srv.Client().Do(req)
	if err == nil {
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want %d", res.StatusCode, http.StatusOK)
		}
		if _, err := io.ReadAll(res.Body); err == nil {
			t.Fatal("a cut download read as complete")
		}
	}

	// Close waits for the handler, so the row is written by now.
	srv.Close()
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Path, "/backups/bkh_1/download") {
			rows++
		}
	}
	if rows != 1 {
		t.Fatalf("audit rows for the cut download = %d, want 1", rows)
	}
}
