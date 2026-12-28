package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientCapabilitiesOnAnOlderServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := NewClient(srv.URL, "t").ClientCapabilities(context.Background())
	if !errors.Is(err, ErrNoCapabilities) {
		t.Fatalf("err = %v, want ErrNoCapabilities", err)
	}
}
