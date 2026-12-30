package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestParkedDeleteAndRestoreAreNotSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"pending_approval":{"id":"da_1"}}`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "tok")
	ctx := context.Background()

	deletes := map[string]func() error{
		"DeleteApp":        func() error { return c.DeleteApp(ctx, "web") },
		"DeleteAppAndData": func() error { _, err := c.DeleteAppAndData(ctx, "web"); return err },
		"Restore":          func() error { return c.RestoreRecentlyDeleted(ctx, "app", "web") },
	}
	for name, call := range deletes {
		var apiErr *APIError
		if err := call(); !errors.As(err, &apiErr) || apiErr.Code != CodeHeldForApproval || !strings.Contains(apiErr.Message, "da_1") {
			t.Errorf("%s = %v, want a held error naming da_1", name, err)
		}
	}
	res, err := c.RestoreRecentlyDeletedResult(ctx, "app", "web")
	if err != nil || res.ApprovalID != "da_1" {
		t.Errorf("restore result = %+v, %v; want approval da_1", res, err)
	}
}
