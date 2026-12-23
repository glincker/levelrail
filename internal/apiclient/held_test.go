package apiclient

import (
	"errors"
	"net/http"
	"testing"
)

func TestHeldResponseIsNotSuccess(t *testing.T) {
	var apiErr *APIError
	err := heldForApproval(http.StatusAccepted, []byte(`{"held":true,"approval_id":"a1","message":"not executed"}`))
	if !errors.As(err, &apiErr) || apiErr.Code != CodeHeldForApproval {
		t.Fatalf("held response = %v, want an error", err)
	}
	if err := heldForApproval(http.StatusAccepted, []byte(`{"id":"d1"}`)); err != nil {
		t.Fatalf("plain 202 = %v, want nil", err)
	}
}
