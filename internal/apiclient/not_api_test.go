package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Another web server on the configured URL must be named as such, never dumped as HTML.
func TestHTMLAnswerNeverReachesTheUser(t *testing.T) {
	for name, status := range map[string]int{"not found": http.StatusNotFound, "ok page": http.StatusOK} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, "<!DOCTYPE HTML>\n<html><body>Error response</body></html>")
			}))
			defer srv.Close()
			_, err := NewClient(srv.URL, "").ListApps(context.Background())
			if err == nil || !strings.Contains(err.Error(), "not a Levelrail API") || !strings.Contains(err.Error(), "--api-url") || strings.Contains(err.Error(), "<html") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
