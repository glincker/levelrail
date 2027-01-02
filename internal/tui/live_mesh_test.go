package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSlowMeshErrorIsReportedUnlessMeshIsOff(t *testing.T) {
	for status, wantErr := range map[int]bool{http.StatusInternalServerError: true, http.StatusNotImplemented: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		got := LiveAPI{Client: apiclient.NewClient(srv.URL, "t")}.Slow(context.Background())
		srv.Close()
		if _, has := got.Errs[SecMesh]; has != wantErr {
			t.Errorf("status %d: mesh error = %v, want %v", status, has, wantErr)
		}
	}
}
