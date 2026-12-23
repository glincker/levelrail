package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestWriteActionLinkErrorStoreUnavailable(t *testing.T) {
	rec := httptest.NewRecorder()
	writeActionLinkError(rec, fmt.Errorf("%w: %w", alerting.ErrActionLinkUnavailable, errors.New("db busy")))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}
