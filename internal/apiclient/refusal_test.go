package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentRefusalReachesTheCaller(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"no","code":"forbidden","reason_code":"agent_out_of_scope","next":"narrow_the_target"}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL, "t").do(context.Background(), http.MethodPost, "/api/v1/apps", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.ReasonCode != "agent_out_of_scope" || apiErr.Next != "narrow_the_target" {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(err.Error(), "next: narrow_the_target") {
		t.Fatalf("message = %q", err.Error())
	}
}
