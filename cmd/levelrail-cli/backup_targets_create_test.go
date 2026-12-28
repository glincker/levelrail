package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupTargetsCreate_TestsTheNewLogin(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		want   string
	}{
		{"passes", http.StatusNoContent, "test passed"},
		{"fails", http.StatusBadGateway, "backup-targets test bt_1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/test") {
					w.WriteHeader(tt.status)
					return
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"bt_1","name":"n","provider":"aws"}`))
			}))
			t.Cleanup(srv.Close)
			_, stderr := runCLIExpectOK(t, []string{"backup-targets", "create", "--name", "n", "--provider", "aws", "--bucket", "b", "--access-key-id", "a", "--secret-access-key", "s", "--api-url", srv.URL})
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr = %q, want %q", stderr, tt.want)
			}
		})
	}
}
