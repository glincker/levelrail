package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestTLSLibraryClient(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	ctx := context.Background()
	if _, err := c.ValidateTLSLibraryCert(ctx, TLSLibraryUpload{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RollbackTLSLibraryCert(ctx, "a/b", 2); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteTLSLibraryCert(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /api/v1/tls/library/validate", "POST /api/v1/tls/library/a%2Fb/rollback", "DELETE /api/v1/tls/library/c1"}
	if !slices.Equal(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}
