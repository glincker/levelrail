package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOfflineDriveWithoutFolderWritesNothing(t *testing.T) {
	rt, _ := newTestRouter(t)
	for _, h := range []http.HandlerFunc{rt.handleApproveOfflineDrive, rt.handleSyncOfflineDrive} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, "/", nil))
		if w.Code != http.StatusConflict {
			t.Errorf("status = %d, want 409", w.Code)
		}
	}
}
