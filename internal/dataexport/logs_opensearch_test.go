package dataexport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

func TestOpenSearchSender(t *testing.T) {
	var auth, path, body string
	reply := `{"errors":false}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		auth, path, body = r.Header.Get("Authorization"), r.URL.Path, string(b)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	s := &openSearchSender{url: OpenSearchBulkURL(srv.URL), client: srv.Client(), headers: openSearchAuthHeaders("", "k1"), index: "app-logs", source: "test"}
	recs := []LogRecord{{Time: time.Unix(1, 0), App: "web", Stream: "stdout", Level: "info", Message: "hello"}}

	if err := s.send(context.Background(), recs); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if auth != "ApiKey k1" || path != "/_bulk" || len(lines) != 2 || !strings.HasSuffix(body, "\n") ||
		!strings.Contains(lines[0], `"_index":"app-logs"`) || !strings.Contains(lines[1], `"message":"hello"`) {
		t.Fatalf("auth %q path %q body %q", auth, path, body)
	}
	if got := openSearchAuthHeaders("u", "p")["Authorization"]; got != "Basic dTpw" {
		t.Fatalf("basic header %q", got)
	}

	reply = `{"errors":true,"items":[{"create":{"status":409}},{"create":{"status":429,"error":{"type":"busy"}}}]}`
	var perm *permanentError
	if err := s.send(context.Background(), recs); err == nil || errors.As(err, &perm) {
		t.Fatalf("want retryable error, got %v", err)
	}
	reply = `{"errors":true,"items":[{"create":{"status":400,"error":{"type":"mapping"}}}]}`
	if err := s.send(context.Background(), recs); err == nil || !strings.Contains(err.Error(), "mapping") {
		t.Fatalf("want item error, got %v", err)
	}

	t.Setenv(AllowPrivateEnv, "false")
	t.Setenv(netguard.AllowPrivateEnv, "false")
	s.client = newHTTPClient()
	if err := s.send(context.Background(), recs); !errors.Is(err, ErrBlockedDestination) && (err == nil || !strings.Contains(err.Error(), "blocked")) {
		t.Fatalf("loopback dial must be blocked, got %v", err)
	}
	_, err := NewService(Deps{}).Create(context.Background(), Input{
		Name: "os", Kind: store.ExportKindLogsOpenSearch, Endpoint: "http://169.254.169.254", Options: store.ExportOptions{Index: "app-logs"},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("metadata endpoint must be refused, got %v", err)
	}
}
