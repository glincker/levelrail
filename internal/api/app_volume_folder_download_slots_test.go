package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/volumefiles"
)

func TestVolumeFolderDownloadIsCapped(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rt := &Router{}
	rt.folderDownloads.Store(int64(volumefiles.FolderDownloads()))
	rt.downloadVolumeFolder(rec, req, nil, "vol", "data", archiveTarGz)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "30" {
		t.Errorf("Retry-After = %q, want 30", got)
	}
}
