package api

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestModeSuggestionReadsTheManagedMarkerAndNeedsRoot(t *testing.T) {
	old := modeReadFile
	t.Cleanup(func() { modeReadFile = old })
	modeReadFile = func(p string) ([]byte, error) {
		if p == managedMarkerPath {
			return []byte("runtime=lima\nhost=MacBook Pro\n"), nil
		}
		return nil, os.ErrNotExist
	}
	t.Setenv("APP_LOCAL_MODE", "1")
	h := newCodeHarness(t, false)
	rec := h.send(http.MethodGet, "/api/v1/system/mode-suggestion", "", "", adminSessionForTest(t, h))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"computer"`) || !strings.Contains(rec.Body.String(), `"reason_code":"managed_vm"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := h.rt.localModeResource(); !got.ManagedVM || got.HostLabel != "MacBook Pro" {
		t.Fatalf("local mode %+v", got)
	}
	if rec = h.send(http.MethodGet, "/api/v1/system/mode-suggestion", "", "", h.userSession()); rec.Code != http.StatusForbidden {
		t.Fatalf("member = %d", rec.Code)
	}
	if rec = h.send(http.MethodGet, "/api/v1/system/mode-suggestion", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d", rec.Code)
	}
}
