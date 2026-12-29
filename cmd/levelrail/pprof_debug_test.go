package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPprofMuxServesGoroutineLeakProfile(t *testing.T) {
	rec := httptest.NewRecorder()
	pprofMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/goroutineleak?debug=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}
